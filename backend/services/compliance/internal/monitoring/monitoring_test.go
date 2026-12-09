package monitoring

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// Each typology has a scenario that produces the expected case.
func TestBacktest_TypologiesProduceTheExpectedCases(t *testing.T) {
	res, err := Backtest(context.Background(), DefaultRules(), nil, Typologies())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if !r.Pass {
			t.Errorf("%s: %v (hits %v)", r.Scenario, r.Mismatches, r.Last.Hits)
		}
	}
	if len(res) != len(Typologies()) {
		t.Fatalf("ran %d scenarios", len(res))
	}
}

func TestBacktest_CorridorRiskPlusNewPayeeReachesReviewScore(t *testing.T) {
	// 20 (new payee) + 30 (high-risk corridor) = 50: scored, no case...
	sc := []Scenario{{Name: "c", WantRule: RuleCorridorRisk, WantCase: false, Steps: []Step{{0, "u", 80_000, "risky:x"}}}}
	res, _ := Backtest(context.Background(), DefaultRules(), map[string]Risk{"risky": RiskHigh}, sc)
	if !res[0].Pass || res[0].Last.Score != 50 {
		t.Fatalf("%+v", res[0])
	}
	// ...but a prior case adds 15: 65 >= 60 goes to enhanced due diligence.
	sc = []Scenario{{Name: "d", WantRule: RuleCorridorRisk, WantCase: true, Steps: []Step{
		{0, "u", 10_000, "x:1"}, {time.Hour, "u", 10_000, "x:2"}, {2 * time.Hour, "u", 10_000, "x:3"}, {3 * time.Hour, "u", 10_000, "x:4"}, // spread opens a case
		{4 * time.Hour, "u", 80_000, "risky:x"}}}}
	res, _ = Backtest(context.Background(), DefaultRules(), map[string]Risk{"risky": RiskHigh}, sc)
	if !res[0].Pass || res[0].Last.Score < ReviewScore {
		t.Fatalf("%+v", res[0])
	}
}

func TestBacktest_ReportsAMissedTypology(t *testing.T) {
	sc := []Scenario{{Name: "x", WantRule: RuleFanIn, WantCase: true, Steps: []Step{{0, "u", 100, "p:1"}}}}
	res, _ := Backtest(context.Background(), DefaultRules(), nil, sc)
	if res[0].Pass || len(res[0].Mismatches) != 2 {
		t.Fatalf("%+v", res[0])
	}
}

func testEngine() *Engine {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	n := 0
	return &Engine{Store: NewMemStore(), Rules: DefaultRules(), NewID: func() string { n++; return strconv.Itoa(n) }, Now: func() time.Time { return now }}
}

func TestAssess_IsIdempotentPerTransfer(t *testing.T) {
	e := testEngine()
	for i, p := range []string{"p:1", "p:2", "p:3"} {
		if _, err := e.Assess(context.Background(), Transfer{ID: "t" + p, UserID: "u", AmountMinor: 10_000, Payee: p}); err != nil {
			t.Fatal(i, err)
		}
	}
	tr := Transfer{ID: "t4", UserID: "u", AmountMinor: 10_000, Payee: "p:4"}
	a1, _ := e.Assess(context.Background(), tr)
	a2, _ := e.Assess(context.Background(), tr) // a retried check
	if !a1.Hold || a1.CaseID == "" || a2.CaseID != a1.CaseID {
		t.Fatalf("first %+v, retry %+v", a1, a2)
	}
}

func TestCase_Lifecycle(t *testing.T) {
	ctx := context.Background()
	e := testEngine()
	var a Assessment
	for _, p := range []string{"p:1", "p:2", "p:3", "p:4"} {
		a, _ = e.Assess(ctx, Transfer{ID: "t" + p, UserID: "u", AmountMinor: 10_000, Payee: p})
	}
	c, _, _ := e.Store.GetCase(ctx, a.CaseID)
	if c.DueAt.Sub(c.OpenedAt) != CaseSLA || len(c.Hits) == 0 || c.Hits[0].Rule != RuleSpread || c.Hits[0].Version != 1 {
		t.Fatalf("case = %+v", c)
	}
	state := func() Status { ev, _ := e.Store.CaseEvents(ctx, a.CaseID); return CaseStatus(ev) }
	if state() != StatusOpen {
		t.Fatal(state())
	}
	if err := e.Assign(ctx, a.CaseID, "officer-1"); err != nil || state() != StatusAssigned {
		t.Fatal(err, state())
	}
	if err := e.Close(ctx, a.CaseID, "officer-1", "MAYBE", "x"); err == nil {
		t.Fatal("unknown disposition accepted")
	}
	if err := e.Close(ctx, a.CaseID, "officer-1", FalsePositive, " "); err == nil {
		t.Fatal("close without a note accepted")
	}
	if err := e.Close(ctx, a.CaseID, "officer-1", FalsePositive, "family, known recipients"); err != nil || state() != StatusClosed {
		t.Fatal(err, state())
	}
	if err := e.AddNote(ctx, a.CaseID, "officer-2", "late note"); !errors.Is(err, ErrCaseClosed) {
		t.Fatalf("closed case changed: %v", err)
	}
	if err := e.Assign(ctx, "nope", "x"); !errors.Is(err, ErrCaseNotFound) {
		t.Fatal(err)
	}
	if err := e.Assign(ctx, a.CaseID, ""); err == nil {
		t.Fatal("anonymous change accepted")
	}
}

func TestFileReport_IsIdempotentAndClosesCase(t *testing.T) {
	ctx := context.Background()
	e := testEngine()
	store := e.Store.(*MemStore)
	opened, err := store.OpenCase(ctx, Case{ID: "case-1", TransferID: "transfer-1", UserID: "user-1", OpenedAt: time.Unix(1, 0), DueAt: time.Unix(2, 0)})
	if err != nil {
		t.Fatal(err)
	}

	r1, err := e.FileReport(ctx, opened.ID, "request-1", "officer-1", "suspicious activity")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := e.FileReport(ctx, opened.ID, "request-1", "officer-1", "suspicious activity")
	if err != nil {
		t.Fatal("idempotent retry: ", err)
	}
	if r2.ID != r1.ID || r2.FiledAt != r1.FiledAt {
		t.Fatalf("retry returned a different report: first=%+v retry=%+v", r1, r2)
	}
	if _, err := e.FileReport(ctx, opened.ID, "request-1", "officer-1", "changed narrative"); !errors.Is(err, ErrReportKeyConflict) {
		t.Fatalf("changed request accepted: %v", err)
	}
	if _, err := e.FileReport(ctx, opened.ID, "request-2", "officer-1", "another report"); !errors.Is(err, ErrReportExists) {
		t.Fatalf("second report accepted: %v", err)
	}
	events, err := store.CaseEvents(ctx, opened.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Kind != EventClosed || events[1].Disposition != ReportFiled {
		t.Fatalf("report did not append one closing event: %+v", events)
	}
}

func TestFileReport_RejectsAlreadyClosedCase(t *testing.T) {
	ctx := context.Background()
	e := testEngine()
	store := e.Store.(*MemStore)
	_, err := store.OpenCase(ctx, Case{ID: "case-closed", TransferID: "transfer-closed", UserID: "user-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddCaseEvent(ctx, CaseEvent{CaseID: "case-closed", Kind: EventClosed, Disposition: FalsePositive}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.FileReport(ctx, "case-closed", "request-1", "officer-1", "late report"); !errors.Is(err, ErrCaseClosed) {
		t.Fatalf("report on closed case returned %v", err)
	}
}
