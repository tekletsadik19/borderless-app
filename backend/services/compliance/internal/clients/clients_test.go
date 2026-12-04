package clients

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

// fakePA implements only the KYC calls; anything else panics.
type fakePA struct {
	partneradaptersv1.PartnerAdaptersServiceClient
	err        error
	review     *partneradaptersv1.GetKycReviewResponse
	lastUpload *partneradaptersv1.UploadKycDocumentRequest
}

func (f *fakePA) GetKycReview(context.Context, *partneradaptersv1.GetKycReviewRequest, ...grpc.CallOption) (*partneradaptersv1.GetKycReviewResponse, error) {
	return f.review, f.err
}

func (f *fakePA) UploadKycDocument(_ context.Context, r *partneradaptersv1.UploadKycDocumentRequest, _ ...grpc.CallOption) (*partneradaptersv1.UploadKycDocumentResponse, error) {
	f.lastUpload = r
	return &partneradaptersv1.UploadKycDocumentResponse{}, f.err
}

func TestKycVendor_ErrorMapping(t *testing.T) {
	for code, want := range map[codes.Code]error{
		codes.Unavailable:        kyc.ErrVendorUnavailable,
		codes.DeadlineExceeded:   kyc.ErrVendorUnavailable,
		codes.InvalidArgument:    kyc.ErrInvalid,
		codes.FailedPrecondition: kyc.ErrVendorRefused,
		codes.NotFound:           kyc.ErrVendorRefused,
	} {
		v := KycVendor{Client: &fakePA{err: status.Error(code, "x")}, PartnerID: "sumsub"}
		if _, err := v.GetReview(context.Background(), "a"); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", code, err, want)
		}
	}
	v := KycVendor{Client: &fakePA{err: status.Error(codes.Internal, "boom")}}
	if _, err := v.GetReview(context.Background(), "a"); err == nil || errors.Is(err, kyc.ErrVendorUnavailable) {
		t.Errorf("internal: err = %v", err)
	}
}

func TestKycVendor_ReviewAndUploadMapping(t *testing.T) {
	pa := &fakePA{review: &partneradaptersv1.GetKycReviewResponse{Status: partneradaptersv1.KycReviewStatus_KYC_REVIEW_STATUS_RETRY, RejectLabels: []string{"BLURRY"}, Simulated: true}}
	v := KycVendor{Client: pa, PartnerID: "sumsub"}
	r, err := v.GetReview(context.Background(), "a")
	if err != nil || r.Status != adapters.ReviewRetry || len(r.RejectLabels) != 1 || !r.Simulated {
		t.Fatalf("review = %+v, %v", r, err)
	}
	if err := v.AddDocument(context.Background(), adapters.DocumentUpload{ApplicantID: "a", Type: adapters.DocumentSelfie, CountryCode: "NL", Content: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if pa.lastUpload.GetDocumentType() != partneradaptersv1.KycDocumentType_KYC_DOCUMENT_TYPE_SELFIE || pa.lastUpload.GetPartnerId() != "sumsub" {
		t.Fatalf("upload = %v", pa.lastUpload)
	}
	for s := range partneradaptersv1.KycReviewStatus_name {
		if s != 0 && reviewFromProto(partneradaptersv1.KycReviewStatus(s)) == "" {
			t.Errorf("review status %d unmapped", s)
		}
	}
}
