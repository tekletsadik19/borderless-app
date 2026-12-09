package postgres

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
)

// The typology scenarios run against Postgres as well as memory.
func TestMonitoringStore_TypologiesAndCaseHistory(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	store := NewMonitoringStore(pool)
	run := uuid.NewString()[:8]
	now := time.Now()
	eng := &monitoring.Engine{Store: store, Rules: monitoring.DefaultRules(), NewID: uuid.NewString, Now: func() time.Time { return now }}
	tr := func(i int, user string, amt int64, payee string) monitoring.Transfer {
		return monitoring.Transfer{ID: run + "-" + user + "-" + strconv.Itoa(i), UserID: run + user, AmountMinor: amt, Currency: "EUR", Payee: "telebirr:" + run + payee}
	}

	// mule fan-in: four senders, one recipient
	var a monitoring.Assessment
	for i, u := range []string{"s1", "s2", "s3", "s4"} {
		now = now.Add(time.Minute)
		var err error
		if a, err = eng.Assess(ctx, tr(i, u, 10_000, "mule")); err != nil {
			t.Fatal(err)
		}
	}
	if !a.Hold || a.CaseID == "" || a.Hits[0].Rule != monitoring.RuleFanIn {
		t.Fatalf("assessment = %+v", a)
	}
	// a retry returns the same case
	again, _ := eng.Assess(ctx, tr(3, "s4", 10_000, "mule"))
	if again.CaseID != a.CaseID {
		t.Fatalf("retry opened another case: %s vs %s", again.CaseID, a.CaseID)
	}

	// structuring, remembered across calls
	for i, amt := range []int64{95_000, 90_000, 99_000} {
		now = now.Add(time.Hour)
		a, _ = eng.Assess(ctx, tr(i, "st", amt, "x"))
	}
	if a.CaseID == "" || a.Hits[0].Rule != monitoring.RuleStructuring {
		t.Fatalf("structuring = %+v", a)
	}

	// case lifecycle, closing once, history immutable
	c, found, err := store.GetCase(ctx, a.CaseID)
	if err != nil || !found || len(c.Hits) == 0 || c.Hits[0].Evidence["window_hours"] == nil {
		t.Fatalf("case = %+v %v %v", c, found, err)
	}
	if err := eng.Assign(ctx, c.ID, "officer"); err != nil {
		t.Fatal(err)
	}
	if err := eng.Close(ctx, c.ID, "officer", monitoring.FalsePositive, "documented family support"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddCaseEvent(ctx, monitoring.CaseEvent{CaseID: c.ID, Kind: monitoring.EventClosed, Actor: "other", Disposition: monitoring.Escalated, At: now}); err == nil {
		t.Fatal("a case closed twice")
	}
	ev, _ := store.CaseEvents(ctx, c.ID)
	if len(ev) != 3 || monitoring.CaseStatus(ev) != monitoring.StatusClosed {
		t.Fatalf("events = %+v", ev)
	}
	if _, err := pool.Exec(ctx, `UPDATE aml_cases SET score = 0 WHERE id = $1`, c.ID); err == nil {
		t.Fatal("cases must be append-only")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM aml_case_events WHERE case_id = $1`, c.ID); err == nil {
		t.Fatal("case events must be append-only")
	}
}

func TestMonitoringStore_FileReport_IsEncryptedAppendOnlyAndIdempotent(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	wrapper, err := piivault.NewLocalWrapper("monitoring-test", bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	vault := piivault.New(pool, wrapper, 0)
	store := NewMonitoringStore(pool, vault)
	now := time.Now().UTC().Truncate(time.Microsecond)
	caseID := uuid.NewString()
	userID := "str-user-" + uuid.NewString()
	if _, err := store.OpenCase(ctx, monitoring.Case{ID: caseID, TransferID: "str-transfer-" + uuid.NewString(), UserID: userID, OpenedAt: now, DueAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	report := monitoring.Report{ID: uuid.NewString(), CaseID: caseID, UserID: userID, IdempotencyKey: "str-request-" + uuid.NewString(), Narrative: "multiple linked transfers require review", FiledBy: "officer-1", FiledAt: now}
	first, err := store.FileReport(ctx, report)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != report.ID {
		t.Fatalf("first report = %+v, want %+v", first, report)
	}
	var ciphertext []byte
	if err := pool.QueryRow(ctx, `SELECT narrative_ciphertext FROM str_reports WHERE id = $1`, report.ID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if len(ciphertext) == 0 || bytes.Contains(ciphertext, []byte(report.Narrative)) {
		t.Fatalf("narrative is not opaque ciphertext: %x", ciphertext)
	}
	opened, err := vault.Open(ctx, userID, "str.report", ciphertext)
	if err != nil || string(opened) != report.Narrative {
		t.Fatalf("vault round trip = %q, %v", opened, err)
	}

	retry := report
	retry.ID = uuid.NewString()
	got, err := store.FileReport(ctx, retry)
	if err != nil || got.ID != report.ID {
		t.Fatalf("idempotent retry = %+v, %v", got, err)
	}
	conflict := retry
	conflict.Narrative = "different evidence"
	if _, err := store.FileReport(ctx, conflict); !errors.Is(err, monitoring.ErrReportKeyConflict) {
		t.Fatalf("conflicting retry = %v, want ErrReportKeyConflict", err)
	}
	events, err := store.CaseEvents(ctx, caseID)
	if err != nil || len(events) != 2 || events[1].Disposition != monitoring.ReportFiled {
		t.Fatalf("case events = %+v, %v", events, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE str_reports SET filed_by = 'tampered' WHERE id = $1`, report.ID); err == nil {
		t.Fatal("STR reports must be append-only")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM str_reports WHERE id = $1`, report.ID); err == nil {
		t.Fatal("STR reports must not be deleted")
	}
}
