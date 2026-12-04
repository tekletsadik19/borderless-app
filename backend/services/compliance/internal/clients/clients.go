// Package clients adapts other services' gRPC APIs to the interfaces the
// compliance domain needs.
package clients

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// KycVendor reaches the KYC vendor through partner-adapters, the only
// service that talks to partners. It implements
// adapters.IdentityVerificationPort for one vendor partner ID.
type KycVendor struct {
	Client    partneradaptersv1.PartnerAdaptersServiceClient
	PartnerID string
}

var _ adapters.IdentityVerificationPort = KycVendor{}

// vendorError maps partner-adapters' status codes onto kyc errors.
func vendorError(op string, err error) error {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf("%s: %w", op, kyc.ErrVendorUnavailable)
	case codes.InvalidArgument:
		return fmt.Errorf("%s: %w: %s", op, kyc.ErrInvalid, status.Convert(err).Message())
	case codes.FailedPrecondition, codes.NotFound:
		return fmt.Errorf("%s: %w: %s", op, kyc.ErrVendorRefused, status.Convert(err).Message())
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}

// CreateApplicant implements adapters.IdentityVerificationPort.
func (v KycVendor) CreateApplicant(ctx context.Context, req adapters.ApplicantRequest) (adapters.Applicant, error) {
	res, err := v.Client.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{
		PartnerId: v.PartnerID, UserId: req.UserID, FirstName: req.FirstName, LastName: req.LastName,
		DateOfBirth: req.DateOfBirth, CountryCode: req.CountryCode,
	})
	if err != nil {
		return adapters.Applicant{}, vendorError("create applicant", err)
	}
	return adapters.Applicant{ApplicantID: res.GetApplicantId(), Simulated: res.GetSimulated()}, nil
}

// IssueSDKToken implements adapters.IdentityVerificationPort.
func (v KycVendor) IssueSDKToken(ctx context.Context, userID string) (adapters.SDKToken, error) {
	res, err := v.Client.IssueKycSdkToken(ctx, &partneradaptersv1.IssueKycSdkTokenRequest{PartnerId: v.PartnerID, UserId: userID})
	if err != nil {
		return adapters.SDKToken{}, vendorError("issue sdk token", err)
	}
	return adapters.SDKToken{Token: res.GetToken(), ExpiresAt: time.Unix(res.GetExpiresAtUnix(), 0), Simulated: res.GetSimulated()}, nil
}

var documentTypes = map[adapters.DocumentType]partneradaptersv1.KycDocumentType{
	adapters.DocumentPassport:        partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_PASSPORT,
	adapters.DocumentIDCard:          partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_ID_CARD,
	adapters.DocumentResidencePermit: partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_RESIDENCE_PERMIT,
	adapters.DocumentSelfie:          partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_SELFIE,
}

// AddDocument implements adapters.IdentityVerificationPort.
func (v KycVendor) AddDocument(ctx context.Context, doc adapters.DocumentUpload) error {
	_, err := v.Client.UploadKycDocument(ctx, &partneradaptersv1.UploadKycDocumentRequest{
		PartnerId: v.PartnerID, ApplicantId: doc.ApplicantID, DocumentType: documentTypes[doc.Type],
		CountryCode: doc.CountryCode, Content: doc.Content,
	})
	if err != nil {
		return vendorError("upload document", err)
	}
	return nil
}

// SubmitForReview implements adapters.IdentityVerificationPort.
func (v KycVendor) SubmitForReview(ctx context.Context, applicantID string) error {
	if _, err := v.Client.SubmitKycApplicant(ctx, &partneradaptersv1.SubmitKycApplicantRequest{PartnerId: v.PartnerID, ApplicantId: applicantID}); err != nil {
		return vendorError("submit applicant", err)
	}
	return nil
}

// GetReview implements adapters.IdentityVerificationPort.
func (v KycVendor) GetReview(ctx context.Context, applicantID string) (adapters.Review, error) {
	res, err := v.Client.GetKycReview(ctx, &partneradaptersv1.GetKycReviewRequest{PartnerId: v.PartnerID, ApplicantId: applicantID})
	if err != nil {
		return adapters.Review{}, vendorError("get review", err)
	}
	return adapters.Review{Status: reviewFromProto(res.GetStatus()), RejectLabels: res.GetRejectLabels(), Simulated: res.GetSimulated()}, nil
}

// reviewFromProto maps partner-adapters' review status.
func reviewFromProto(s partneradaptersv1.KycReviewStatus) adapters.ReviewStatus {
	switch s {
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_INIT:
		return adapters.ReviewInit
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_PENDING:
		return adapters.ReviewPending
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_APPROVED:
		return adapters.ReviewApproved
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY:
		return adapters.ReviewRetry
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_REJECTED:
		return adapters.ReviewRejected
	case partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_ON_HOLD:
		return adapters.ReviewOnHold
	default:
		return ""
	}
}
