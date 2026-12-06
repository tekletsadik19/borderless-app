package simulated

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
)

type fakeKycRecords struct {
	docs      []adapters.DocumentType
	submitted bool
}

func (f *fakeKycRecords) UploadedDocumentTypes(context.Context, string) ([]adapters.DocumentType, error) {
	return f.docs, nil
}

func (f *fakeKycRecords) Submitted(context.Context, string) (bool, error) { return f.submitted, nil }

func newKyc(store *fakeStore, records *fakeKycRecords) *KycAdapter {
	return &KycAdapter{PartnerID: "sumsub", Registry: store, Records: records, Latency: fastLatency, NoBaselineFailures: true}
}

func TestAnswer_MatchesTheIOSStub(t *testing.T) {
	for name, want := range map[string]adapters.ReviewStatus{
		"Tesfaye": adapters.ReviewApproved, "Review": adapters.ReviewOnHold, "reject": adapters.ReviewRejected,
		"RETRY": adapters.ReviewRetry, "": adapters.ReviewApproved,
	} {
		if got := Answer(name); got != want {
			t.Errorf("Answer(%q) = %s, want %s", name, got, want)
		}
	}
	if got := Answer("  Reject\t"); got != adapters.ReviewRejected {
		t.Errorf("surrounding whitespace is not ignored: %s", got)
	}
}

func TestKycAdapter_FullFlowPerAnswer(t *testing.T) {
	ctx := context.Background()
	for lastName, want := range map[string]adapters.ReviewStatus{
		"Tesfaye": adapters.ReviewApproved, "Review": adapters.ReviewOnHold, "Reject": adapters.ReviewRejected, "Retry": adapters.ReviewRetry,
	} {
		records := &fakeKycRecords{}
		a := newKyc(&fakeStore{}, records)
		app, err := a.CreateApplicant(ctx, adapters.ApplicantRequest{UserID: "u1", LastName: lastName})
		if err != nil || !app.Simulated || !IsSimulatedApplicant(app.ApplicantID) {
			t.Fatalf("%s: CreateApplicant = %+v, %v", lastName, app, err)
		}

		review, err := a.GetReview(ctx, app.ApplicantID)
		if err != nil || review.Status != adapters.ReviewInit {
			t.Fatalf("%s: before submit review = %+v, %v; want INIT", lastName, review, err)
		}

		if err := a.SubmitForReview(ctx, app.ApplicantID); !errors.Is(err, ErrIncomplete) {
			t.Fatalf("%s: submit with no documents = %v, want ErrIncomplete", lastName, err)
		}
		records.docs = []adapters.DocumentType{adapters.DocumentSelfie}
		if err := a.SubmitForReview(ctx, app.ApplicantID); !errors.Is(err, ErrIncomplete) {
			t.Fatalf("%s: submit with only a selfie = %v, want ErrIncomplete", lastName, err)
		}
		records.docs = append(records.docs, adapters.DocumentPassport)
		if err := a.SubmitForReview(ctx, app.ApplicantID); err != nil {
			t.Fatalf("%s: submit = %v", lastName, err)
		}
		records.submitted = true

		review, err = a.GetReview(ctx, app.ApplicantID)
		if err != nil || review.Status != want || !review.Simulated {
			t.Fatalf("%s: review = %+v, %v; want %s", lastName, review, err, want)
		}
		hasLabels := len(review.RejectLabels) > 0
		if wantLabels := slices.Contains([]adapters.ReviewStatus{adapters.ReviewRetry, adapters.ReviewRejected}, want); hasLabels != wantLabels {
			t.Errorf("%s: reject labels = %v", lastName, review.RejectLabels)
		}
	}
}

func TestKycAdapter_ApplicantIDsCarryNoPersonalData(t *testing.T) {
	a := newKyc(&fakeStore{}, &fakeKycRecords{})
	app, _ := a.CreateApplicant(context.Background(), adapters.ApplicantRequest{UserID: "u1", FirstName: "Selam", LastName: "Tesfaye"})
	if strings.Contains(strings.ToLower(app.ApplicantID), "tesfaye") || strings.Contains(strings.ToLower(app.ApplicantID), "selam") {
		t.Fatalf("applicant ID %q leaks the name", app.ApplicantID)
	}
}

func TestKycAdapter_UnknownApplicant(t *testing.T) {
	a := newKyc(&fakeStore{}, &fakeKycRecords{})
	for _, id := range []string{"", "abc", "sim-", "sim-bogus-1", "5f1a"} {
		if _, err := a.GetReview(context.Background(), id); !errors.Is(err, ErrUnknownApplicant) {
			t.Errorf("GetReview(%q) = %v, want ErrUnknownApplicant", id, err)
		}
		if err := a.SubmitForReview(context.Background(), id); !errors.Is(err, ErrUnknownApplicant) {
			t.Errorf("SubmitForReview(%q) = %v, want ErrUnknownApplicant", id, err)
		}
	}
}

func TestKycAdapter_Scenarios(t *testing.T) {
	ctx := context.Background()
	records := &fakeKycRecords{submitted: true}

	down := newKyc(&fakeStore{scenario: ScenarioDown, found: true}, records)
	if _, err := down.CreateApplicant(ctx, adapters.ApplicantRequest{UserID: "u1"}); !errors.Is(err, ErrPartnerUnreachable) {
		t.Fatalf("DOWN: CreateApplicant err = %v", err)
	}

	approved, _ := newKyc(&fakeStore{}, records).CreateApplicant(ctx, adapters.ApplicantRequest{UserID: "u1", LastName: "Tesfaye"})
	declined := newKyc(&fakeStore{scenario: ScenarioDeclined, found: true}, records)
	review, err := declined.GetReview(ctx, approved.ApplicantID)
	if err != nil || review.Status != adapters.ReviewRejected {
		t.Fatalf("DECLINED: review = %+v, %v; want REJECTED", review, err)
	}
}

func TestKycAdapter_SDKTokenExpires(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	a := newKyc(&fakeStore{}, &fakeKycRecords{})
	a.Now = func() time.Time { return now }
	tok, err := a.IssueSDKToken(context.Background(), "u1")
	if err != nil || !tok.Simulated || !strings.HasPrefix(tok.Token, "simulated-") || !tok.ExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("token = %+v, %v", tok, err)
	}
}
