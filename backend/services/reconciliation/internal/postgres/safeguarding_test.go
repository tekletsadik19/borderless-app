package postgres_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/safeguarding"
)

func testStore(t *testing.T) *postgres.Store {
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
	return &postgres.Store{Pool: pgaccesstest.AsRuntimeRole(t, pool, dsn, postgres.MutableTables)}
}

// camt053 renders a one-account statement for a value date.
func camt053(iban, day, amount string) []byte {
	return []byte(fmt.Sprintf(`<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08"><BkToCstmrStmt>
<GrpHdr><MsgId>%s</MsgId></GrpHdr>
<Stmt><Acct><Id><IBAN>%s</IBAN></Id><Ccy>EUR</Ccy></Acct>
<Bal><Tp><CdOrPrtry><Cd>CLBD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">%s</Amt><CdtDbtInd>CRDT</CdtDbtInd><Dt><Dt>%s</Dt></Dt></Bal>
</Stmt></BkToCstmrStmt></Document>`, uuid.NewString(), iban, amount, day))
}

func ingest(t *testing.T, s *postgres.Store, raw []byte) (string, bool) {
	t.Helper()
	b, err := safeguarding.ParseCamt053(raw)
	if err != nil {
		t.Fatal(err)
	}
	id, _, dup, err := s.IngestStatement(context.Background(), raw, "application/xml", b)
	if err != nil {
		t.Fatal(err)
	}
	return id, dup
}

type owed int64

func (o owed) Owed(context.Context, string, time.Time) (int64, error) { return int64(o), nil }

// uniqueDay keeps tests that share one database from seeing each other's
// statements.
func uniqueDay(t *testing.T) time.Time {
	t.Helper()
	n := time.Now().UnixNano()
	return time.Date(2000+int(n%900), time.Month(1+n/7%12), 1+int(n/13%27), 0, 0, 0, 0, time.UTC)
}

func TestIngest_SameBytesOnceAndLatestStatementPerAccountWins(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	day := uniqueDay(t)
	d := day.Format(time.DateOnly)

	first := camt053("DE001", d, "1000.00")
	id, dup := ingest(t, s, first)
	if again, dup2 := ingest(t, s, first); !dup2 || again != id || dup {
		t.Fatalf("re-ingest: id %s vs %s, dup %v", again, id, dup2)
	}
	ingest(t, s, camt053("DE002", d, "250.00"))
	ingest(t, s, camt053("DE001", d, "1200.00")) // a corrected statement for the same account

	held, _, found, err := s.ClosingBalance(ctx, day, "EUR")
	if err != nil || !found || held != 145_000 {
		t.Fatalf("held = %d, %v, %v; want 1200.00 + 250.00", held, found, err)
	}
	if _, _, found, _ := s.ClosingBalance(ctx, day.AddDate(0, 0, 1), "EUR"); found {
		t.Fatal("found a balance for a day with no statement")
	}
}

func TestChecker_OutcomesAreStoredAndBreachesLogged(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	day := uniqueDay(t)
	ingest(t, s, camt053("DE003", day.Format(time.DateOnly), "1000.00"))

	var logs bytes.Buffer
	c := &safeguarding.Checker{Store: s, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), ExcessTolerance: 5_000,
		Now: func() time.Time { return day.Add(30 * time.Hour) }}

	for _, tc := range []struct {
		owed int64
		want safeguarding.Outcome
		log  string
	}{
		{100_000, safeguarding.OK, "safeguarding check passed"},
		{100_001, safeguarding.Shortfall, safeguarding.ShortfallMessage},
		{90_000, safeguarding.Excess, safeguarding.ExcessMessage},
	} {
		logs.Reset()
		c.Required = owed(tc.owed)
		r, err := c.Check(ctx, day, "EUR")
		if err != nil || r.Outcome != tc.want || r.ID == "" {
			t.Fatalf("owed %d: %+v, %v", tc.owed, r, err)
		}
		if !strings.Contains(logs.String(), tc.log) {
			t.Fatalf("owed %d: log %q missing in %s", tc.owed, tc.log, logs.String())
		}
	}
	if got, ok, _ := s.LatestOutcome(ctx, day, "EUR"); !ok || got != safeguarding.Excess {
		t.Fatalf("latest = %s", got)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE safeguarding_checks SET outcome = 'OK'`); err == nil {
		t.Fatal("a stored check was changed")
	}
}

func TestChecker_MissingStatementIsReportedOnlyWhenOverdue(t *testing.T) {
	s := testStore(t)
	day := uniqueDay(t)
	var logs bytes.Buffer
	c := &safeguarding.Checker{Store: s, Required: owed(1), Logger: slog.New(slog.NewJSONHandler(&logs, nil))}

	c.Now = func() time.Time { return day.Add(26 * time.Hour) } // 2h after the day ended: not due yet
	if r, _ := c.Check(context.Background(), day, "EUR"); r.Outcome != safeguarding.NoStatement || strings.Contains(logs.String(), safeguarding.MissingStatementMessage) {
		t.Fatalf("early: %+v %s", r, logs.String())
	}
	c.Now = func() time.Time { return day.Add(40 * time.Hour) }
	if _, err := c.Check(context.Background(), day, "EUR"); err != nil || !strings.Contains(logs.String(), safeguarding.MissingStatementMessage) {
		t.Fatalf("overdue statement not reported: %v %s", err, logs.String())
	}
}

func TestDaily_RechecksUntilAStatementArrivesThenStops(t *testing.T) {
	s := testStore(t)
	day := uniqueDay(t)
	now := day.Add(30 * time.Hour)
	calls := 0
	c := &safeguarding.Checker{Store: s, Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
		Required: countingOwed{n: &calls, v: 1_000}}

	for range 2 {
		if err := c.Daily(context.Background(), []string{"EUR"}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("checked %d times without a statement, want every tick (2)", calls)
	}
	ingest(t, s, camt053("DE004", day.Format(time.DateOnly), "10.00"))
	for range 2 {
		if err := c.Daily(context.Background(), []string{"EUR"}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 3 {
		t.Fatalf("checked %d times, want once more after the statement, then never", calls)
	}
}

type countingOwed struct {
	n *int
	v int64
}

func (c countingOwed) Owed(context.Context, string, time.Time) (int64, error) {
	*c.n++
	return c.v, nil
}

