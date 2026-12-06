package postgres

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/back-office/internal/approval"
)

// EnvDSN names the Postgres the integration tests use (a login that may
// create databases). Tests skip when it is unset.
const EnvDSN = "BACK_OFFICE_TEST_DATABASE_URL"

// newDB creates a throwaway migrated database, dropped when the test ends,
// and returns the owner pool and the runtime-role pool (the owner again
// unless BORDERLESS_TEST_AS_RUNTIME_ROLE is set).
func newDB(t *testing.T) (owner, runtime *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		t.Skip(EnvDSN + " not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "backoffice_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	owner, err = NewPool(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		owner.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	})
	if err := Migrate(owner); err != nil {
		t.Fatal(err)
	}
	return owner, pgaccesstest.AsRuntimeRole(t, owner, u.String(), MutableTables)
}

func noop(context.Context) error { return nil }

func newRequest(t *testing.T, s *Store, maker string, ttl time.Duration) approval.Request {
	t.Helper()
	r := approval.Request{
		ID: uuid.NewString(), Kind: approval.RefundTransfer, Params: approval.Params{UserID: "u1", TransferID: "t1"},
		TargetType: "transfer", TargetID: "t1", Reason: "duplicate charge", Maker: maker,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond), ExpiresAt: time.Now().UTC().Add(ttl).Truncate(time.Microsecond),
	}
	if err := s.CreateRequest(context.Background(), r, noop); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestStore_RequestDecideExecute(t *testing.T) {
	_, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()
	r := newRequest(t, s, "maker@b.example", time.Hour)

	st, err := s.Get(ctx, r.ID)
	if err != nil || st.Status(time.Now()) != approval.Pending || st.Params.TransferID != "t1" || st.Maker != "maker@b.example" {
		t.Fatalf("%+v %v", st, err)
	}

	d := approval.Decision{RequestID: r.ID, Outcome: approval.OutcomeApproved, Checker: "checker@b.example", DecidedAt: time.Now().UTC()}
	if err := s.Decide(ctx, d, noop); err != nil {
		t.Fatal(err)
	}
	// Decided once.
	d2 := d
	d2.Outcome, d2.Checker, d2.Reason = approval.OutcomeRejected, "other@b.example", "no"
	if err := s.Decide(ctx, d2, noop); !errors.Is(err, approval.ErrNotPending) {
		t.Fatalf("second decision: %v", err)
	}

	fail := approval.Execution{ID: uuid.NewString(), RequestID: r.ID, Outcome: approval.ExecFailed, Detail: "unavailable", ExecutedBy: "checker@b.example", ExecutedAt: time.Now().UTC()}
	if ok, err := s.RecordExecution(ctx, fail); err != nil || !ok {
		t.Fatalf("failed attempt: %v %v", ok, err)
	}
	st, _ = s.Get(ctx, r.ID)
	if st.Succeeded || st.LastExecution == nil || st.LastExecution.Outcome != approval.ExecFailed {
		t.Fatalf("%+v", st.LastExecution)
	}
	ok1 := approval.Execution{ID: uuid.NewString(), RequestID: r.ID, Outcome: approval.ExecSucceeded, ExecutedBy: "checker@b.example", ExecutedAt: time.Now().UTC()}
	if ok, err := s.RecordExecution(ctx, ok1); err != nil || !ok {
		t.Fatalf("success: %v %v", ok, err)
	}
	ok2 := ok1
	ok2.ID = uuid.NewString()
	if ok, err := s.RecordExecution(ctx, ok2); err != nil || ok {
		t.Fatalf("a second success must not be stored: %v %v", ok, err)
	}
	st, _ = s.Get(ctx, r.ID)
	if !st.Succeeded || st.LastExecution.Outcome != approval.ExecSucceeded || st.Status(time.Now()) != approval.Approved {
		t.Fatalf("%+v", st)
	}
}

// The database refuses what the service already refuses: belt and braces.
func TestStore_DatabaseEnforcesFourEyesAndExpiry(t *testing.T) {
	_, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()

	r := newRequest(t, s, "Maker@b.example", time.Hour)
	self := approval.Decision{RequestID: r.ID, Outcome: approval.OutcomeApproved, Checker: "maker@B.example", DecidedAt: time.Now().UTC()}
	if err := s.Decide(ctx, self, noop); !errors.Is(err, approval.ErrSelfApproval) {
		t.Fatalf("self approval: %v", err)
	}
	notMaker := approval.Decision{RequestID: r.ID, Outcome: approval.OutcomeWithdrawn, Checker: "x@b.example", DecidedAt: time.Now().UTC()}
	if err := s.Decide(ctx, notMaker, noop); !errors.Is(err, approval.ErrNotMaker) {
		t.Fatalf("withdraw by other: %v", err)
	}

	expired := newRequest(t, s, "maker@b.example", time.Millisecond)
	time.Sleep(10 * time.Millisecond)
	late := approval.Decision{RequestID: expired.ID, Outcome: approval.OutcomeApproved, Checker: "checker@b.example", DecidedAt: time.Now().UTC()}
	if err := s.Decide(ctx, late, noop); !errors.Is(err, approval.ErrExpired) {
		t.Fatalf("late approval: %v", err)
	}

	// Executing something not approved.
	if _, err := s.RecordExecution(ctx, approval.Execution{ID: uuid.NewString(), RequestID: r.ID, Outcome: approval.ExecSucceeded, ExecutedBy: "x", ExecutedAt: time.Now()}); err == nil {
		t.Fatal("execution of an undecided request must fail")
	}
}

func TestStore_HookFailureRollsBack(t *testing.T) {
	_, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()
	boom := errors.New("audit down")
	r := approval.Request{ID: uuid.NewString(), Kind: approval.UnfreezeAccount, Params: approval.Params{UserID: "u"}, TargetType: "account", TargetID: "u",
		Reason: "r", Maker: "m@b.example", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
	if err := s.CreateRequest(ctx, r, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("request must not exist after its audit failed: %v", err)
	}
	ok := newRequest(t, s, "m@b.example", time.Hour)
	d := approval.Decision{RequestID: ok.ID, Outcome: approval.OutcomeApproved, Checker: "c@b.example", DecidedAt: time.Now()}
	if err := s.Decide(ctx, d, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if st, _ := s.Get(ctx, ok.ID); st.Decision != nil {
		t.Fatal("decision must not exist after its audit failed")
	}
	if err := s.AddNote(ctx, Note{ID: uuid.NewString(), UserID: "u", Author: "a", Body: "b", CreatedAt: time.Now()}, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if notes, _ := s.ListNotes(ctx, "u", 10); len(notes) != 0 {
		t.Fatal("note must not exist after its audit failed")
	}
}

func TestStore_WriteOnce(t *testing.T) {
	owner, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()
	r := newRequest(t, s, "m@b.example", time.Hour)
	if err := s.Decide(ctx, approval.Decision{RequestID: r.ID, Outcome: approval.OutcomeApproved, Checker: "c@b.example", DecidedAt: time.Now()}, noop); err != nil {
		t.Fatal(err)
	}
	if err := s.AddNote(ctx, Note{ID: uuid.NewString(), UserID: "u", Author: "a", Body: "b", CreatedAt: time.Now()}, noop); err != nil {
		t.Fatal(err)
	}
	// Even the owner (a superuser locally) cannot rewrite history.
	for _, q := range []string{
		`UPDATE approval_requests SET reason = 'x'`,
		`DELETE FROM approval_requests`,
		`UPDATE approval_decisions SET checker = 'm@b.example'`,
		`DELETE FROM approval_decisions`,
		`UPDATE customer_notes SET body = 'x'`,
		`TRUNCATE customer_notes`,
	} {
		if _, err := owner.Exec(ctx, q); err == nil {
			t.Errorf("%s: want refused", q)
		}
	}
}

func TestStore_ListFilters(t *testing.T) {
	_, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()
	pending := newRequest(t, s, "m@b.example", time.Hour)
	approved := newRequest(t, s, "m@b.example", time.Hour)
	if err := s.Decide(ctx, approval.Decision{RequestID: approved.ID, Outcome: approval.OutcomeApproved, Checker: "c@b.example", DecidedAt: time.Now()}, noop); err != nil {
		t.Fatal(err)
	}
	expired := newRequest(t, s, "m@b.example", time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	now := time.Now()
	for status, want := range map[approval.Status]string{approval.Pending: pending.ID, approval.Approved: approved.ID, approval.Expired: expired.ID} {
		got, err := s.List(ctx, Filter{Status: status}, now)
		if err != nil || len(got) != 1 || got[0].ID != want {
			t.Errorf("%s: %v %v", status, got, err)
		}
	}
	all, err := s.List(ctx, Filter{Kind: approval.RefundTransfer, Limit: 2}, now)
	if err != nil || len(all) != 2 || all[0].ID != expired.ID {
		t.Fatalf("newest first, limited: %v %v", all, err)
	}
}

func TestStore_ExecutionLockIsExclusive(t *testing.T) {
	_, pool := newDB(t)
	s := &Store{Pool: pool}
	ctx := context.Background()
	inside := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = s.WithExecutionLock(ctx, "req", func(context.Context) error {
			close(inside)
			<-release
			return nil
		})
	}()
	<-inside
	if err := s.WithExecutionLock(ctx, "req", func(context.Context) error { return nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("second holder: %v", err)
	}
	if err := s.WithExecutionLock(ctx, "other", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("a different request is not blocked: %v", err)
	}
	close(release)
	wg.Wait()
	if err := s.WithExecutionLock(ctx, "req", func(context.Context) error { return nil }); err != nil {
		t.Fatalf("after release: %v", err)
	}
}
