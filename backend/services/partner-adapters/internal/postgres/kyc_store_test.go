package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/adapters"
)

func TestKycStore_ApplicantsAreOnePerUserAndPartner(t *testing.T) {
	pool := testPool(t)
	store := NewKycStore(pool)
	ctx := context.Background()
	user := "user-" + uuid.NewString()

	first, err := store.InsertApplicant(ctx, KycApplicant{ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", UserID: user})
	if err != nil {
		t.Fatal(err)
	}
	// A second applicant for the same user and vendor loses: the first stays.
	second, err := store.InsertApplicant(ctx, KycApplicant{ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", UserID: user, Simulated: true})
	if err != nil || second.ApplicantID != first.ApplicantID || second.Simulated {
		t.Fatalf("second insert = %+v, %v; want the first applicant", second, err)
	}
	got, err := store.ApplicantForUser(ctx, "sumsub", user)
	if err != nil || got.ApplicantID != first.ApplicantID || got.CreatedAt.IsZero() {
		t.Fatalf("ApplicantForUser = %+v, %v", got, err)
	}
	if _, err := store.Applicant(ctx, "missing-"+uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing applicant: %v", err)
	}
	if _, err := store.ApplicantForUser(ctx, "onfido", user); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other partner: %v", err)
	}
}

func TestKycStore_DocumentsSubmissionsAndWebhooks(t *testing.T) {
	pool := testPool(t)
	store := NewKycStore(pool)
	ctx := context.Background()
	a, err := store.InsertApplicant(ctx, KycApplicant{ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", UserID: "user-" + uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}

	for _, dt := range []adapters.DocumentType{adapters.DocumentSelfie, adapters.DocumentPassport, adapters.DocumentPassport} {
		if err := store.RecordDocument(ctx, a.ApplicantID, dt, []byte{0xff, 0xd8, 0xff}); err != nil {
			t.Fatal(err)
		}
	}
	types, err := store.UploadedDocumentTypes(ctx, a.ApplicantID)
	if err != nil || !slices.Equal(types, []adapters.DocumentType{adapters.DocumentPassport, adapters.DocumentSelfie}) {
		t.Fatalf("types = %v, %v", types, err)
	}

	if ok, _ := store.Submitted(ctx, a.ApplicantID); ok {
		t.Fatal("submitted before submission")
	}
	if err := store.RecordSubmission(ctx, a.ApplicantID); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Submitted(ctx, a.ApplicantID); !ok || err != nil {
		t.Fatalf("Submitted = %v, %v", ok, err)
	}

	key := uuid.NewString()
	if ok, _ := store.WebhookProcessed(ctx, key); ok {
		t.Fatal("processed before recording")
	}
	r := WebhookReceipt{EventKey: key, PartnerID: "sumsub", ApplicantID: a.ApplicantID, EventType: "applicantReviewed", ReviewStatus: "APPROVED"}
	for range 2 { // a second record of the same delivery is not an error
		if err := store.RecordWebhook(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := store.WebhookProcessed(ctx, key); !ok || err != nil {
		t.Fatalf("WebhookProcessed = %v, %v", ok, err)
	}
}

func TestRegistryStore_HasLiveModes(t *testing.T) {
	store := NewRegistryStore(testPool(t))
	ctx := context.Background()
	if err := store.SetMode(ctx, "KYC", "live-"+uuid.NewString(), adapters.ModeLiveSandbox); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.HasLiveModes(ctx); err != nil || !ok {
		t.Fatalf("HasLiveModes = %v, %v; want true", ok, err)
	}
}

func TestKycTables_AreAppendOnly(t *testing.T) {
	pool := testPool(t)
	store := NewKycStore(pool)
	ctx := context.Background()
	a, err := store.InsertApplicant(ctx, KycApplicant{ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", UserID: "user-" + uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	_ = store.RecordSubmission(ctx, a.ApplicantID)
	_ = store.RecordDocument(ctx, a.ApplicantID, adapters.DocumentSelfie, []byte{1})
	_ = store.RecordWebhook(ctx, WebhookReceipt{EventKey: uuid.NewString(), PartnerID: "sumsub", ApplicantID: a.ApplicantID, EventType: "x"})

	for _, stmt := range []string{
		`UPDATE kyc_applicants SET user_id = 'someone-else' WHERE applicant_id = $1`,
		`DELETE FROM kyc_applicants WHERE applicant_id = $1`,
		`UPDATE kyc_documents SET size_bytes = 2 WHERE applicant_id = $1`,
		`DELETE FROM kyc_documents WHERE applicant_id = $1`,
		`DELETE FROM kyc_submissions WHERE applicant_id = $1`,
		`UPDATE kyc_webhook_receipts SET review_status = 'APPROVED' WHERE applicant_id = $1`,
		`DELETE FROM kyc_webhook_receipts WHERE applicant_id = $1`,
	} {
		if _, err := pool.Exec(ctx, stmt, a.ApplicantID); err == nil {
			t.Errorf("%s: succeeded, want it refused", stmt)
		}
	}
}
