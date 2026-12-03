package runner

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/recon"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("RECONCILIATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("RECONCILIATION_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := postgres.NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pgaccesstest.AsRuntimeRole(t, pool, dsn, postgres.MutableTables)
}

type fakeSources struct {
	lines        []recon.StatementLine
	instructions []recon.Instruction
	bookings     []recon.Booking
	fail         error
	calls        int
}

func (f *fakeSources) Statement(context.Context, string, time.Time) (Statement, error) {
	f.calls++
	if f.fail != nil {
		return Statement{}, f.fail
	}
	return Statement{Lines: f.lines, Raw: []byte("raw-csv"), ContentType: "text/csv", Simulated: true}, nil
}
func (f *fakeSources) Instructions(context.Context, string, time.Time, time.Time) ([]recon.Instruction, error) {
	return f.instructions, nil
}
func (f *fakeSources) Bookings(context.Context, string, string, time.Time, time.Time) ([]recon.Booking, error) {
	return f.bookings, nil
}

var (
	day     = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	morning = day.Add(33 * time.Hour)
)

func etb(n int64) recon.Money { return recon.Money{Minor: n, Currency: "ETB"} }

// a partner name unique to each test, since the database is shared.
func partner(t *testing.T) string {
	return "p-" + strings.ReplaceAll(t.Name(), "/", "-") + "-" + time.Now().Format("150405.000000")
}

func TestRun_StoresEvidenceAndLogsBreaks(t *testing.T) {
	pool := testPool(t)
	var logs bytes.Buffer
	src := &fakeSources{
		lines: []recon.StatementLine{
			{PartnerReference: "p-ok", OurReference: "ok", Amount: etb(1000)},
			{PartnerReference: "p-bad", OurReference: "bad", Amount: etb(999)},
		},
		instructions: []recon.Instruction{
			{PayoutID: "p-ok", TransferID: "ok", Amount: etb(1000), Status: "PAID", CreatedAt: day.Add(time.Hour)},
			{PayoutID: "p-bad", TransferID: "bad", Amount: etb(1000), Status: "PAID", CreatedAt: day.Add(time.Hour)},
		},
		bookings: []recon.Booking{{TransferID: "ok", Amount: etb(1000)}, {TransferID: "bad", Amount: etb(1000)}},
	}
	store := &postgres.Store{Pool: pool}
	r := &Runner{Sources: src, Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Now: func() time.Time { return morning }}
	p := partner(t)

	run, items, err := r.Run(context.Background(), p, day.Add(15*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if run.Summary.Matched != 1 || run.Summary.Breaks != 1 || run.MatchRate != 0.5 || !run.Simulated || len(items) != 2 {
		t.Fatalf("run = %+v", run)
	}
	if !strings.Contains(logs.String(), `"msg":"reconciliation break"`) || !strings.Contains(logs.String(), `"reason":"AMOUNT_MISMATCH"`) {
		t.Fatalf("break not logged: %s", logs.String())
	}

	got, stored, err := store.GetRun(context.Background(), run.ID)
	if err != nil || got.StatementSHA256 == "" || len(stored) != 2 {
		t.Fatalf("stored run = %+v, %d items, %v", got, len(stored), err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE recon_items SET status = 'MATCHED' WHERE run_id = $1`, run.ID); err == nil {
		t.Fatal("stored evidence was changed")
	}
}

func TestExceptions_OnlyTheLatestRunAndResolutionsStick(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	src := &fakeSources{
		lines:        []recon.StatementLine{{PartnerReference: "p-x", OurReference: "x", Amount: etb(5)}},
		instructions: []recon.Instruction{{PayoutID: "p-x", TransferID: "x", Amount: etb(4), Status: "PAID", CreatedAt: day}},
		bookings:     []recon.Booking{{TransferID: "x", Amount: etb(4)}},
	}
	store := &postgres.Store{Pool: pool}
	r := &Runner{Sources: src, Store: store, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return morning }}
	p := partner(t)

	if _, _, err := r.Run(ctx, p, day); err != nil {
		t.Fatal(err)
	}
	first, _ := store.OpenExceptions(ctx, p)
	if len(first) != 1 {
		t.Fatalf("open = %+v", first)
	}

	// The rerun supersedes the first run: its break is the only open one.
	r.Now = func() time.Time { return morning.Add(time.Hour) }
	if _, _, err := r.Run(ctx, p, day); err != nil {
		t.Fatal(err)
	}
	open, _ := store.OpenExceptions(ctx, p)
	if len(open) != 1 || open[0].ID == first[0].ID {
		t.Fatalf("open after rerun = %+v", open)
	}
	if err := store.Resolve(ctx, first[0].ID, "ops@borderless", "x", audited); !errors.Is(err, postgres.ErrNotCurrent) {
		t.Fatalf("resolving a superseded item: %v", err)
	}

	// Fail closed: if the audit record cannot be written, nothing is resolved.
	auditDown := errors.New("audit unavailable")
	if err := store.Resolve(ctx, open[0].ID, "ops@borderless", "n", func(context.Context, postgres.Resolution) error {
		return auditDown
	}); !errors.Is(err, auditDown) {
		t.Fatalf("resolve with audit down: %v", err)
	}
	if still, _ := store.OpenExceptions(ctx, p); len(still) != 1 {
		t.Fatalf("resolved without an audit record: open = %+v", still)
	}

	var got postgres.Resolution
	if err := store.Resolve(ctx, open[0].ID, "ops@borderless", "partner corrected the amount", func(_ context.Context, r postgres.Resolution) error {
		got = r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.ItemID != open[0].ID || got.RunID != open[0].RunID || got.PartnerID != p || got.TransferID != "x" ||
		got.Actor != "ops@borderless" || got.Note != "partner corrected the amount" || !got.Simulated {
		t.Errorf("audited resolution = %+v", got)
	}
	if left, _ := store.OpenExceptions(ctx, p); len(left) != 0 {
		t.Fatalf("still open after resolving: %+v", left)
	}
}

func audited(context.Context, postgres.Resolution) error { return nil }

func TestResolve_OnlyBreaks(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	src := &fakeSources{
		lines:        []recon.StatementLine{{PartnerReference: "p-ok", OurReference: "ok", Amount: etb(1)}},
		instructions: []recon.Instruction{{PayoutID: "p-ok", TransferID: "ok", Amount: etb(1), Status: "PAID", CreatedAt: day}},
		bookings:     []recon.Booking{{TransferID: "ok", Amount: etb(1)}},
	}
	store := &postgres.Store{Pool: pool}
	r := &Runner{Sources: src, Store: store, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return morning }}
	run, _, err := r.Run(ctx, partner(t), day)
	if err != nil {
		t.Fatal(err)
	}
	_, items, _ := store.GetRun(ctx, run.ID)
	if err := store.Resolve(ctx, items[0].ID, "ops", "n", audited); !errors.Is(err, postgres.ErrNotABreak) {
		t.Fatalf("resolving a match: %v", err)
	}
	if err := store.Resolve(ctx, "not-a-uuid", "ops", "n", audited); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("unknown item: %v", err)
	}
}

func TestScheduler_RunsMissingDaysOnceAndRerunsPending(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := morning
	src := &fakeSources{
		// Instructed late on the value date and not on the statement yet: pending.
		instructions: []recon.Instruction{{PayoutID: "p-late", TransferID: "late", Amount: etb(1), Status: "PAID", CreatedAt: day.Add(23 * time.Hour)}},
	}
	store := &postgres.Store{Pool: pool}
	r := &Runner{Sources: src, Store: store, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	s := &Scheduler{Runner: r, Pool: pool, Partners: []string{partner(t)}}

	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if src.calls != 2 { // yesterday and the day before, both missing
		t.Fatalf("first tick fetched %d statements, want 2", src.calls)
	}
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if src.calls != 2 {
		t.Fatalf("a second tick soon after reran %d days", src.calls-2)
	}
	now = now.Add(7 * time.Hour) // past RerunPendingAfter: only the day with a pending item reruns
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if src.calls != 3 {
		t.Fatalf("rerun after the pending window fetched %d, want 1 more", src.calls-2)
	}
}

func TestScheduler_OneFailingPartnerDoesNotStopTheRest(t *testing.T) {
	pool := testPool(t)
	failing := &fakeSources{fail: errors.New("sftp down")}
	r := &Runner{Sources: failing, Store: &postgres.Store{Pool: pool}, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return morning }}
	s := &Scheduler{Runner: r, Pool: pool, Partners: []string{partner(t) + "a", partner(t) + "b"}}
	if err := s.Tick(context.Background()); err == nil {
		t.Fatal("want the partner error reported")
	}
	if failing.calls != 4 {
		t.Fatalf("tried %d statements, want 4 (2 partners x 2 days)", failing.calls)
	}
}
