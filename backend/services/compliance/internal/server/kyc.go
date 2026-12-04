package server

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// DemoUserID is used when a request has no x-user-id and AllowDemoUser is
// set: local development only.
const DemoUserID = "demo-user"

// KycServer implements kycv1.KycServiceServer, the app's side of identity
// verification. On the mobile front it sits behind libs/bearerauth, which
// sets x-user-id from the verified token: every call acts on that user.
type KycServer struct {
	kycv1.UnimplementedKycServiceServer
	Svc           *kyc.Service
	AllowDemoUser bool
	Logger        *slog.Logger
}

var _ kycv1.KycServiceServer = (*KycServer)(nil)

func (s *KycServer) userID(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && v[0] != "" {
			return v[0], nil
		}
	}
	if s.AllowDemoUser {
		return DemoUserID, nil
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

// StartVerification implements kycv1.KycServiceServer.
func (s *KycServer) StartVerification(ctx context.Context, req *kycv1.StartVerificationRequest) (*kycv1.StartVerificationResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	a := req.GetApplicant()
	res, err := s.Svc.Start(ctx, uid, fromProtoDocument(req.GetDocumentType()), kyc.Details{
		FirstName: a.GetFirstName(), LastName: a.GetLastName(),
		BirthYear: int(a.GetBirthYear()), BirthMonth: int(a.GetBirthMonth()), BirthDay: int(a.GetBirthDay()),
		CountryCode: a.GetCountryCode(),
	})
	if err != nil {
		return nil, toStatus(s.Logger, err)
	}
	return &kycv1.StartVerificationResponse{
		VerificationId:        res.SessionID,
		SdkAccessToken:        res.SDKToken,
		SdkTokenExpiresAtUnix: res.TokenExpiresAt.Unix(),
		Status:                toProtoStatus(res.Status),
	}, nil
}

// UploadDocument implements kycv1.KycServiceServer.
func (s *KycServer) UploadDocument(ctx context.Context, req *kycv1.UploadDocumentRequest) (*kycv1.UploadDocumentResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	var photo kyc.PhotoKind
	switch req.GetPhoto() {
	case kycv1.PhotoKind_PHOTO_KIND_DOCUMENT_FRONT:
		photo = kyc.PhotoDocumentFront
	case kycv1.PhotoKind_PHOTO_KIND_SELFIE:
		photo = kyc.PhotoSelfie
	}
	if err := s.Svc.Upload(ctx, uid, req.GetVerificationId(), photo, req.GetJpeg()); err != nil {
		return nil, toStatus(s.Logger, err)
	}
	return &kycv1.UploadDocumentResponse{}, nil
}

// SubmitVerification implements kycv1.KycServiceServer.
func (s *KycServer) SubmitVerification(ctx context.Context, req *kycv1.SubmitVerificationRequest) (*kycv1.SubmitVerificationResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.Svc.Submit(ctx, uid, req.GetVerificationId())
	if err != nil {
		return nil, toStatus(s.Logger, err)
	}
	return &kycv1.SubmitVerificationResponse{Status: toProtoStatus(st)}, nil
}

// GetVerificationStatus implements kycv1.KycServiceServer.
func (s *KycServer) GetVerificationStatus(ctx context.Context, _ *kycv1.GetVerificationStatusRequest) (*kycv1.GetVerificationStatusResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.Svc.Status(ctx, uid)
	if err != nil {
		return nil, toStatus(s.Logger, err)
	}
	return &kycv1.GetVerificationStatusResponse{Status: toProtoStatus(st)}, nil
}

// RecordKycReview implements compliancev1.ComplianceServiceServer.
func (s *Server) RecordKycReview(ctx context.Context, req *compliancev1.RecordKycReviewRequest) (*compliancev1.RecordKycReviewResponse, error) {
	if s.Kyc == nil {
		return nil, status.Error(codes.Unimplemented, "kyc is not configured")
	}
	review := adapters.Review{Status: fromProtoReview(req.GetReviewStatus()), RejectLabels: req.GetRejectLabels(), Simulated: req.GetSimulated()}
	if review.Status == "" {
		return nil, status.Error(codes.InvalidArgument, "review_status is required")
	}
	st, changed, err := s.Kyc.RecordReview(ctx, req.GetUserId(), req.GetApplicantId(), review, req.GetEventKey())
	if err != nil {
		return nil, toStatus(nil, err)
	}
	return &compliancev1.RecordKycReviewResponse{State: toProtoState(st.State), Changed: changed}, nil
}

// GetKycStatus implements compliancev1.ComplianceServiceServer. It reads
// the stored state only: internal callers should not trigger vendor calls.
func (s *Server) GetKycStatus(ctx context.Context, req *compliancev1.GetKycStatusRequest) (*compliancev1.GetKycStatusResponse, error) {
	if s.Kyc == nil {
		return nil, status.Error(codes.Unimplemented, "kyc is not configured")
	}
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}
	t, err := s.Kyc.Store.Latest(ctx, req.GetUserId())
	switch {
	case errors.Is(err, kyc.ErrNotFound):
		return &compliancev1.GetKycStatusResponse{State: kycv1.VerificationState_VERIFICATION_STATE_NOT_STARTED}, nil
	case err != nil:
		return nil, toStatus(nil, err)
	}
	return &compliancev1.GetKycStatusResponse{State: toProtoState(t.To), UpdatedAtUnix: t.At.Unix()}, nil
}

func toStatus(logger *slog.Logger, err error) error {
	switch {
	case errors.Is(err, kyc.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, kyc.ErrNotFound):
		return status.Error(codes.NotFound, "verification not found")
	case errors.Is(err, kyc.ErrUnknownApplicant):
		return status.Error(codes.NotFound, "unknown applicant")
	case errors.Is(err, kyc.ErrCannotStart):
		return status.Error(codes.FailedPrecondition, "verification_cannot_start")
	case errors.Is(err, kyc.ErrNotPending):
		return status.Error(codes.FailedPrecondition, "no_verification_in_progress")
	case errors.Is(err, kyc.ErrVendorRefused):
		return status.Error(codes.FailedPrecondition, "verification_provider_refused")
	case errors.Is(err, kyc.ErrVendorUnavailable):
		return status.Error(codes.Unavailable, "the verification provider could not be reached; try again")
	case errors.Is(err, kyc.ErrConflict):
		return status.Error(codes.Aborted, "concurrent update; try again")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "timed out")
	default:
		if logger != nil {
			logger.Error("kyc: internal error", "error", err)
		}
		return status.Error(codes.Internal, "internal error")
	}
}

func fromProtoDocument(t kycv1.DocumentType) adapters.DocumentType {
	switch t {
	case kycv1.DocumentType_DOCUMENT_TYPE_PASSPORT:
		return adapters.DocumentPassport
	case kycv1.DocumentType_DOCUMENT_TYPE_ID_CARD:
		return adapters.DocumentIDCard
	case kycv1.DocumentType_DOCUMENT_TYPE_RESIDENCE_PERMIT:
		return adapters.DocumentResidencePermit
	default:
		return ""
	}
}

func fromProtoReview(s compliancev1.KycReviewStatus) adapters.ReviewStatus {
	switch s {
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_INIT:
		return adapters.ReviewInit
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_PENDING:
		return adapters.ReviewPending
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED:
		return adapters.ReviewApproved
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY:
		return adapters.ReviewRetry
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_REJECTED:
		return adapters.ReviewRejected
	case compliancev1.KycReviewStatus_KYC_REVIEW_STATUS_ON_HOLD:
		return adapters.ReviewOnHold
	default:
		return ""
	}
}

func toProtoState(s kyc.State) kycv1.VerificationState {
	switch s {
	case kyc.NotStarted:
		return kycv1.VerificationState_VERIFICATION_STATE_NOT_STARTED
	case kyc.Pending:
		return kycv1.VerificationState_VERIFICATION_STATE_PENDING
	case kyc.Verified:
		return kycv1.VerificationState_VERIFICATION_STATE_VERIFIED
	case kyc.RetryRequired:
		return kycv1.VerificationState_VERIFICATION_STATE_RETRY_REQUIRED
	case kyc.Rejected:
		return kycv1.VerificationState_VERIFICATION_STATE_REJECTED
	case kyc.ManualReview:
		return kycv1.VerificationState_VERIFICATION_STATE_MANUAL_REVIEW
	default:
		return kycv1.VerificationState_VERIFICATION_STATE_UNSPECIFIED
	}
}

func toProtoStatus(st kyc.Status) *kycv1.VerificationStatus {
	out := &kycv1.VerificationStatus{State: toProtoState(st.State), CanStart: st.CanStart, Simulated: st.Simulated}
	if !st.UpdatedAt.IsZero() {
		out.UpdatedAtUnix = st.UpdatedAt.Unix()
	}
	return out
}
