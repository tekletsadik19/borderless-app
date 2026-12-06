package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

func newApplicant(t *testing.T, store *KycStore) string {
	t.Helper()
	user := "user-" + uuid.NewString()
	if _, err := store.CreateApplicant(context.Background(), kyc.Applicant{UserID: user, ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	return user
}

func TestKycStore_ApplicantAndSession(t *testing.T) {
	store := NewKycStore(testPool(t))
	ctx := context.Background()
	user := "user-" + uuid.NewString()

	if _, err := store.Applicant(ctx, user); !errors.Is(err, kyc.ErrNotFound) {
		t.Fatalf("missing applicant: %v", err)
	}
	first, err := store.CreateApplicant(ctx, kyc.Applicant{UserID: user, ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateApplicant(ctx, kyc.Applicant{UserID: user, ApplicantID: "app-" + uuid.NewString(), PartnerID: "sumsub", Simulated: true})
	if err != nil || second.ApplicantID != first.ApplicantID || second.Simulated {
		t.Fatalf("second applicant = %+v, %v; want the first", second, err)
	}

	id := uuid.NewString()
	if err := store.CreateSession(ctx, kyc.Session{ID: id, UserID: user, DocumentType: adapters.DocumentIDCard, CountryCode: "NL"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Session(ctx, id)
	if err != nil || got.UserID != user || got.DocumentType != adapters.DocumentIDCard || got.CountryCode != "NL" {
		t.Fatalf("session = %+v, %v", got, err)
	}
	for _, bad := range []string{uuid.NewString(), "not-a-uuid", ""} {
		if _, err := store.Session(ctx, bad); !errors.Is(err, kyc.ErrNotFound) {
			t.Errorf("Session(%q) = %v, want ErrNotFound", bad, err)
		}
	}
}

func TestKycStore_TransitionsChainAndDeduplicate(t *testing.T) {
	store := NewKycStore(testPool(t))
	ctx := context.Background()
	user := newApplicant(t, store)
	at := time.Now().UTC().Truncate(time.Microsecond)

	if _, err := store.Latest(ctx, user); !errors.Is(err, kyc.ErrNotFound) {
		t.Fatalf("no history: %v", err)
	}
	start := kyc.Transition{UserID: user, Seq: 1, From: kyc.NotStarted, To: kyc.Pending, Source: kyc.SourceStart, Simulated: true, At: at}
	if err := store.Append(ctx, start); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(ctx, start); !errors.Is(err, kyc.ErrConflict) {
		t.Fatalf("same seq twice: %v, want ErrConflict", err)
	}
	review := kyc.Transition{UserID: user, Seq: 2, From: kyc.Pending, To: kyc.RetryRequired, Source: kyc.SourceWebhook,
		Review: adapters.ReviewRetry, RejectLabels: []string{"UNSATISFACTORY_PHOTOS"}, EventKey: "evt-1", At: at}
	if err := store.Append(ctx, review); err != nil {
		t.Fatal(err)
	}
	dup := kyc.Transition{UserID: user, Seq: 3, From: kyc.RetryRequired, To: kyc.Verified, Source: kyc.SourceWebhook, Review: adapters.ReviewApproved, EventKey: "evt-1", At: at}
	if err := store.Append(ctx, dup); !errors.Is(err, kyc.ErrDuplicateEvent) {
		t.Fatalf("same event twice: %v, want ErrDuplicateEvent", err)
	}

	latest, err := store.Latest(ctx, user)
	if err != nil || latest.Seq != 2 || latest.To != kyc.RetryRequired || latest.EventKey != "evt-1" || latest.Review != adapters.ReviewRetry ||
		len(latest.RejectLabels) != 1 || !latest.At.Equal(at) {
		t.Fatalf("latest = %+v, %v", latest, err)
	}

	// The database keeps the chain intact whatever the caller sends.
	for name, bad := range map[string]kyc.Transition{
		"skips a seq":            {UserID: user, Seq: 4, From: kyc.RetryRequired, To: kyc.Pending, Source: kyc.SourceStart, At: at},
		"wrong from state":       {UserID: user, Seq: 3, From: kyc.Pending, To: kyc.Verified, Source: kyc.SourceWebhook, At: at},
		"first not from scratch": {UserID: newApplicant(t, store), Seq: 1, From: kyc.Pending, To: kyc.Verified, Source: kyc.SourceWebhook, At: at},
		"self transition":        {UserID: user, Seq: 3, From: kyc.RetryRequired, To: kyc.RetryRequired, Source: kyc.SourceWebhook, At: at},
		"unknown user":           {UserID: "nobody-" + uuid.NewString(), Seq: 1, From: kyc.NotStarted, To: kyc.Pending, Source: kyc.SourceStart, At: at},
	} {
		if err := store.Append(ctx, bad); err == nil || errors.Is(err, kyc.ErrConflict) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}

	// Leaving REJECTED is refused by the schema too.
	if err := store.Append(ctx, kyc.Transition{UserID: user, Seq: 3, From: kyc.RetryRequired, To: kyc.Rejected, Source: kyc.SourceWebhook, At: at}); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(ctx, kyc.Transition{UserID: user, Seq: 4, From: kyc.Rejected, To: kyc.Verified, Source: kyc.SourceWebhook, At: at}); err == nil {
		t.Fatal("REJECTED -> VERIFIED was stored")
	}

	history, err := store.History(ctx, user)
	if err != nil || len(history) != 3 || history[0].To != kyc.Pending || history[2].To != kyc.Rejected {
		t.Fatalf("history = %+v, %v", history, err)
	}
}

func TestKycTables_AreAppendOnly(t *testing.T) {
	pool := testPool(t)
	store := NewKycStore(pool)
	ctx := context.Background()
	user := newApplicant(t, store)
	_ = store.CreateSession(ctx, kyc.Session{ID: uuid.NewString(), UserID: user, DocumentType: adapters.DocumentPassport, CountryCode: "DE"})
	_ = store.Append(ctx, kyc.Transition{UserID: user, Seq: 1, From: kyc.NotStarted, To: kyc.Pending, Source: kyc.SourceStart, At: time.Now()})

	for _, stmt := range []string{
		`UPDATE kyc_applicants SET applicant_id = 'x' WHERE user_id = $1`,
		`DELETE FROM kyc_applicants WHERE user_id = $1`,
		`UPDATE kyc_sessions SET country_code = 'FR' WHERE user_id = $1`,
		`DELETE FROM kyc_sessions WHERE user_id = $1`,
		`UPDATE kyc_transitions SET to_state = 'VERIFIED' WHERE user_id = $1`,
		`DELETE FROM kyc_transitions WHERE user_id = $1`,
	} {
		if _, err := pool.Exec(ctx, stmt, user); err == nil {
			t.Errorf("%s: succeeded, want it refused", stmt)
		}
	}
}

// The service on the real store: concurrent reviews for one user leave a
// single, unbroken chain.
func TestKycService_ConcurrentWebhooksOnPostgres(t *testing.T) {
	store := NewKycStore(testPool(t))
	ctx := context.Background()
	user := newApplicant(t, store)
	app, _ := store.Applicant(ctx, user)
	svc := &kyc.Service{Store: store, PartnerID: "sumsub", NewID: uuid.NewString, Now: time.Now}
	if err := store.Append(ctx, kyc.Transition{UserID: user, Seq: 1, From: kyc.NotStarted, To: kyc.Pending, Source: kyc.SourceStart, At: time.Now()}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := svc.RecordReview(ctx, user, app.ApplicantID, adapters.Review{Status: adapters.ReviewApproved}, "evt-"+string(rune('a'+i%2)))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("RecordReview: %v", err)
		}
	}
	history, _ := store.History(ctx, user)
	if len(history) != 2 || history[1].To != kyc.Verified {
		t.Fatalf("history = %+v, want exactly one PENDING -> VERIFIED", history)
	}
}
