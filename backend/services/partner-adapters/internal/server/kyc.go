package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"regexp"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
	"github.com/borderless/backend/services/partner-adapters/internal/sumsub"
)

// SumsubPartnerID is the partner ID of the Sumsub KYC integration.
const SumsubPartnerID = "sumsub"

// MaxKycDocumentBytes bounds one uploaded image.
const MaxKycDocumentBytes = 10 << 20

// KycRecords is the persistence the KYC RPCs need; postgres.KycStore
// implements it.
type KycRecords interface {
	simulated.KycRecords
	InsertApplicant(ctx context.Context, a postgres.KycApplicant) (postgres.KycApplicant, error)
	ApplicantForUser(ctx context.Context, partnerID, userID string) (postgres.KycApplicant, error)
	Applicant(ctx context.Context, applicantID string) (postgres.KycApplicant, error)
	RecordDocument(ctx context.Context, applicantID string, docType adapters.DocumentType, content []byte) error
	RecordSubmission(ctx context.Context, applicantID string) error
}

// LiveKycVendor is a real KYC vendor (Sumsub). Mode says which
// environment its credentials belong to, so sandbox credentials can never
// serve a partner the registry has set to LIVE_PROD, or the reverse.
type LiveKycVendor interface {
	adapters.IdentityVerificationPort
	Mode() adapters.Mode
	SimulateReview(ctx context.Context, applicantID string, status adapters.ReviewStatus, rejectLabels []string) error
}

var _ LiveKycVendor = (*sumsub.Client)(nil)

// liveVendor returns the real vendor for partnerID in mode, or an error
// status saying why there is none.
func (s *Server) liveVendor(partnerID string, mode adapters.Mode) (LiveKycVendor, error) {
	if partnerID != SumsubPartnerID {
		return nil, status.Errorf(codes.FailedPrecondition, "no live KYC integration for partner %q", partnerID)
	}
	if s.KycLive == nil {
		return nil, status.Error(codes.FailedPrecondition, "sumsub is not configured (SUMSUB_APP_TOKEN, SUMSUB_SECRET_KEY, SUMSUB_LEVEL_NAME)")
	}
	if s.KycLive.Mode() != mode {
		return nil, status.Errorf(codes.FailedPrecondition, "sumsub credentials are for %s but the registry says %s", s.KycLive.Mode(), mode)
	}
	return s.KycLive, nil
}

// kycVendorForMode picks the vendor the registry configures for partnerID:
// used before the user has an applicant.
func (s *Server) kycVendorForMode(ctx context.Context, partnerID string) (adapters.IdentityVerificationPort, error) {
	mode, err := s.Registry.Mode(ctx, registry.CapabilityKYC, partnerID)
	if err != nil {
		return nil, modeStatus(err)
	}
	if mode == adapters.ModeSimulated {
		return s.KycSimulated(partnerID), nil
	}
	return s.liveVendor(partnerID, mode)
}

// kycVendorFor picks the vendor that issued an applicant: a simulated
// applicant stays with the simulator even if the partner has since gone
// live, and a real one is only ever sent to the real vendor.
func (s *Server) kycVendorFor(ctx context.Context, a postgres.KycApplicant) (adapters.IdentityVerificationPort, error) {
	if a.Simulated {
		if !s.Registry.SimulationAllowed() {
			return nil, status.Errorf(codes.FailedPrecondition, "applicant %s was created by the simulator, which is disabled here (PARTNER_SIMULATION_ALLOWED=false)", a.ApplicantID)
		}
		return s.KycSimulated(a.PartnerID), nil
	}
	mode, err := s.Registry.Mode(ctx, registry.CapabilityKYC, a.PartnerID)
	if err != nil {
		return nil, modeStatus(err)
	}
	if mode == adapters.ModeSimulated {
		return nil, status.Errorf(codes.FailedPrecondition, "applicant %s is with the live vendor but %s is now simulated", a.ApplicantID, a.PartnerID)
	}
	return s.liveVendor(a.PartnerID, mode)
}

// applicant loads an applicant and checks it belongs to partnerID.
func (s *Server) applicant(ctx context.Context, partnerID, applicantID string) (postgres.KycApplicant, error) {
	if partnerID == "" || applicantID == "" {
		return postgres.KycApplicant{}, status.Error(codes.InvalidArgument, "partner_id and applicant_id are required")
	}
	a, err := s.KycRecords.Applicant(ctx, applicantID)
	if errors.Is(err, postgres.ErrNotFound) || (err == nil && a.PartnerID != partnerID) {
		return postgres.KycApplicant{}, status.Errorf(codes.NotFound, "applicant %s not found", applicantID)
	}
	if err != nil {
		return postgres.KycApplicant{}, status.Errorf(codes.Internal, "load applicant: %v", err)
	}
	return a, nil
}

var (
	datePattern    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	countryPattern = regexp.MustCompile(`^[A-Za-z]{2}$`)
)

// CreateKycApplicant implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) CreateKycApplicant(ctx context.Context, req *partneradaptersv1.CreateKycApplicantRequest) (*partneradaptersv1.CreateKycApplicantResponse, error) {
	switch {
	case req.GetPartnerId() == "" || req.GetUserId() == "":
		return nil, status.Error(codes.InvalidArgument, "partner_id and user_id are required")
	case req.GetDateOfBirth() != "" && !datePattern.MatchString(req.GetDateOfBirth()):
		return nil, status.Error(codes.InvalidArgument, "date_of_birth must be YYYY-MM-DD")
	case req.GetCountryCode() != "" && !countryPattern.MatchString(req.GetCountryCode()):
		return nil, status.Error(codes.InvalidArgument, "country_code must be ISO 3166-1 alpha-2")
	}

	existing, err := s.KycRecords.ApplicantForUser(ctx, req.GetPartnerId(), req.GetUserId())
	switch {
	case err == nil:
		return &partneradaptersv1.CreateKycApplicantResponse{ApplicantId: existing.ApplicantID, Simulated: existing.Simulated}, nil
	case !errors.Is(err, postgres.ErrNotFound):
		return nil, status.Errorf(codes.Internal, "load applicant: %v", err)
	}

	vendor, err := s.kycVendorForMode(ctx, req.GetPartnerId())
	if err != nil {
		return nil, err
	}
	created, err := vendor.CreateApplicant(ctx, adapters.ApplicantRequest{
		UserID:      req.GetUserId(),
		FirstName:   req.GetFirstName(),
		LastName:    req.GetLastName(),
		DateOfBirth: req.GetDateOfBirth(),
		CountryCode: req.GetCountryCode(),
	})
	if err != nil {
		return nil, kycStatus("create applicant", err)
	}
	rec, err := s.KycRecords.InsertApplicant(ctx, postgres.KycApplicant{
		ApplicantID: created.ApplicantID, PartnerID: req.GetPartnerId(), UserID: req.GetUserId(), Simulated: created.Simulated,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "persist applicant: %v", err)
	}
	return &partneradaptersv1.CreateKycApplicantResponse{ApplicantId: rec.ApplicantID, Simulated: rec.Simulated}, nil
}

// IssueKycSdkToken implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) IssueKycSdkToken(ctx context.Context, req *partneradaptersv1.IssueKycSdkTokenRequest) (*partneradaptersv1.IssueKycSdkTokenResponse, error) {
	if req.GetPartnerId() == "" || req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "partner_id and user_id are required")
	}
	var vendor adapters.IdentityVerificationPort
	existing, err := s.KycRecords.ApplicantForUser(ctx, req.GetPartnerId(), req.GetUserId())
	switch {
	case err == nil:
		vendor, err = s.kycVendorFor(ctx, existing)
	case errors.Is(err, postgres.ErrNotFound):
		vendor, err = s.kycVendorForMode(ctx, req.GetPartnerId())
	default:
		err = status.Errorf(codes.Internal, "load applicant: %v", err)
	}
	if err != nil {
		return nil, err
	}
	tok, err := vendor.IssueSDKToken(ctx, req.GetUserId())
	if err != nil {
		return nil, kycStatus("issue sdk token", err)
	}
	return &partneradaptersv1.IssueKycSdkTokenResponse{Token: tok.Token, ExpiresAtUnix: tok.ExpiresAt.Unix(), Simulated: tok.Simulated}, nil
}

// jpegMagic starts every JPEG file.
var jpegMagic = []byte{0xff, 0xd8, 0xff}

// UploadKycDocument implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) UploadKycDocument(ctx context.Context, req *partneradaptersv1.UploadKycDocumentRequest) (*partneradaptersv1.UploadKycDocumentResponse, error) {
	docType, ok := fromProtoDocumentType(req.GetDocumentType())
	switch {
	case !ok:
		return nil, status.Error(codes.InvalidArgument, "document_type is required")
	case !countryPattern.MatchString(req.GetCountryCode()):
		return nil, status.Error(codes.InvalidArgument, "country_code must be ISO 3166-1 alpha-2")
	case len(req.GetContent()) == 0 || len(req.GetContent()) > MaxKycDocumentBytes:
		return nil, status.Errorf(codes.InvalidArgument, "content must be 1 byte to %d MiB", MaxKycDocumentBytes>>20)
	case !bytes.HasPrefix(req.GetContent(), jpegMagic):
		return nil, status.Error(codes.InvalidArgument, "content must be a JPEG image")
	}
	a, err := s.applicant(ctx, req.GetPartnerId(), req.GetApplicantId())
	if err != nil {
		return nil, err
	}
	vendor, err := s.kycVendorFor(ctx, a)
	if err != nil {
		return nil, err
	}
	if err := vendor.AddDocument(ctx, adapters.DocumentUpload{
		ApplicantID: a.ApplicantID, Type: docType, CountryCode: req.GetCountryCode(), Content: req.GetContent(),
	}); err != nil {
		return nil, kycStatus("upload document", err)
	}
	if err := s.KycRecords.RecordDocument(ctx, a.ApplicantID, docType, req.GetContent()); err != nil {
		return nil, status.Errorf(codes.Internal, "record document: %v", err)
	}
	return &partneradaptersv1.UploadKycDocumentResponse{Simulated: a.Simulated}, nil
}

// SubmitKycApplicant implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) SubmitKycApplicant(ctx context.Context, req *partneradaptersv1.SubmitKycApplicantRequest) (*partneradaptersv1.SubmitKycApplicantResponse, error) {
	a, err := s.applicant(ctx, req.GetPartnerId(), req.GetApplicantId())
	if err != nil {
		return nil, err
	}
	vendor, err := s.kycVendorFor(ctx, a)
	if err != nil {
		return nil, err
	}
	if err := vendor.SubmitForReview(ctx, a.ApplicantID); err != nil {
		return nil, kycStatus("submit applicant", err)
	}
	if err := s.KycRecords.RecordSubmission(ctx, a.ApplicantID); err != nil {
		return nil, status.Errorf(codes.Internal, "record submission: %v", err)
	}
	return &partneradaptersv1.SubmitKycApplicantResponse{Simulated: a.Simulated}, nil
}

// GetKycReview implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) GetKycReview(ctx context.Context, req *partneradaptersv1.GetKycReviewRequest) (*partneradaptersv1.GetKycReviewResponse, error) {
	a, err := s.applicant(ctx, req.GetPartnerId(), req.GetApplicantId())
	if err != nil {
		return nil, err
	}
	review, err := s.FetchKycReview(ctx, a)
	if err != nil {
		return nil, err
	}
	return &partneradaptersv1.GetKycReviewResponse{Status: toProtoReviewStatus(review.Status), RejectLabels: review.RejectLabels, Simulated: review.Simulated}, nil
}

// FetchKycReview asks the vendor that issued an applicant for its current
// review. The webhook handler uses it too: webhooks carry IDs only.
func (s *Server) FetchKycReview(ctx context.Context, a postgres.KycApplicant) (adapters.Review, error) {
	vendor, err := s.kycVendorFor(ctx, a)
	if err != nil {
		return adapters.Review{}, err
	}
	review, err := vendor.GetReview(ctx, a.ApplicantID)
	if err != nil {
		return adapters.Review{}, kycStatus("get review", err)
	}
	review.Simulated = a.Simulated
	return review, nil
}

// SimulateKycReview implements partneradaptersv1.PartnerAdaptersServiceServer.
func (s *Server) SimulateKycReview(ctx context.Context, req *partneradaptersv1.SimulateKycReviewRequest) (*partneradaptersv1.SimulateKycReviewResponse, error) {
	a, err := s.applicant(ctx, req.GetPartnerId(), req.GetApplicantId())
	if err != nil {
		return nil, err
	}
	if a.Simulated {
		return nil, status.Error(codes.FailedPrecondition, "simulated applicants are decided by last name (see partner-adapters README)")
	}
	mode, err := s.Registry.Mode(ctx, registry.CapabilityKYC, a.PartnerID)
	if err != nil {
		return nil, modeStatus(err)
	}
	if mode != adapters.ModeLiveSandbox {
		return nil, status.Errorf(codes.FailedPrecondition, "review simulation needs LIVE_SANDBOX; %s is %s", a.PartnerID, mode)
	}
	vendor, err := s.liveVendor(a.PartnerID, mode)
	if err != nil {
		return nil, err
	}
	want := fromProtoReviewStatus(req.GetStatus())
	if want != adapters.ReviewApproved && want != adapters.ReviewRetry && want != adapters.ReviewRejected {
		return nil, status.Error(codes.InvalidArgument, "status must be APPROVED, RETRY or REJECTED")
	}
	if err := vendor.SimulateReview(ctx, a.ApplicantID, want, req.GetRejectLabels()); err != nil {
		return nil, kycStatus("simulate review", err)
	}
	return &partneradaptersv1.SimulateKycReviewResponse{}, nil
}

// kycStatus maps a vendor error to a gRPC status.
func kycStatus(op string, err error) error {
	var apiErr *sumsub.APIError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Errorf(codes.DeadlineExceeded, "%s: %v", op, err)
	case errors.Is(err, context.Canceled):
		return status.Errorf(codes.Canceled, "%s: %v", op, err)
	case errors.Is(err, simulated.ErrPartnerUnreachable), errors.Is(err, sumsub.ErrUnavailable):
		return status.Errorf(codes.Unavailable, "%s: PARTNER_UNREACHABLE", op)
	case errors.Is(err, simulated.ErrDeclined):
		return status.Errorf(codes.FailedPrecondition, "%s: DECLINED", op)
	case errors.Is(err, simulated.ErrIncomplete):
		return status.Errorf(codes.FailedPrecondition, "%s: %v", op, err)
	case errors.Is(err, simulated.ErrUnknownApplicant):
		return status.Errorf(codes.NotFound, "%s: %v", op, err)
	case errors.As(err, &apiErr):
		switch apiErr.Status {
		case http.StatusNotFound:
			return status.Errorf(codes.NotFound, "%s: %s", op, apiErr.Description)
		case http.StatusBadRequest:
			return status.Errorf(codes.InvalidArgument, "%s: %s", op, apiErr.Description)
		default:
			return status.Errorf(codes.FailedPrecondition, "%s: %s", op, apiErr.Description)
		}
	default:
		return status.Errorf(codes.Internal, "%s: %v", op, err)
	}
}

func fromProtoDocumentType(t partneradaptersv1.KycDocumentType) (adapters.DocumentType, bool) {
	switch t {
	case partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_PASSPORT:
		return adapters.DocumentPassport, true
	case partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_ID_CARD:
		return adapters.DocumentIDCard, true
	case partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_RESIDENCE_PERMIT:
		return adapters.DocumentResidencePermit, true
	case partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_SELFIE:
		return adapters.DocumentSelfie, true
	default:
		return "", false
	}
}

var reviewStatusToProto = map[adapters.ReviewStatus]partneradaptersv1.KycReviewStatus{
	adapters.ReviewInit:     partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_INIT,
	adapters.ReviewPending:  partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_PENDING,
	adapters.ReviewApproved: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED,
	adapters.ReviewRetry:    partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY,
	adapters.ReviewRejected: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_REJECTED,
	adapters.ReviewOnHold:   partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_ON_HOLD,
}

func toProtoReviewStatus(s adapters.ReviewStatus) partneradaptersv1.KycReviewStatus {
	return reviewStatusToProto[s] // UNSPECIFIED for anything unknown
}

func fromProtoReviewStatus(p partneradaptersv1.KycReviewStatus) adapters.ReviewStatus {
	for k, v := range reviewStatusToProto {
		if v == p {
			return k
		}
	}
	return ""
}
