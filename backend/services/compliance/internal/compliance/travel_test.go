package compliance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/borderless/backend/services/compliance/internal/limits"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

type fakeTravel struct {
	err   error
	calls int
	got   travel.Payee
}

func (f *fakeTravel) Make(_ context.Context, _, _ string, _ int64, _ string, p travel.Payee) (travel.Record, error) {
	f.calls++
	f.got = p
	return travel.Record{}, f.err
}

func TestCheckTransferTo_TravelRefusalIsNotAHold(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	gate := &fakeGate{}
	svc.Parties = gate
	svc.Travel = &fakeTravel{err: &travel.Refusal{Code: travel.CodePayerNotVerified, Reason: "verify first"}}

	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"},
		Beneficiary{RecipientID: "r1", Name: "Almaz", Account: "telebirr:911"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != OutcomeRefused || res.RefusalCode != travel.CodePayerNotVerified || res.PlainLanguageReason != "verify first" || res.HoldID != "" {
		t.Fatalf("result = %+v", res)
	}
	if len(store.holds) != 0 || len(store.calls) != 0 {
		t.Fatalf("a refusal must create no hold and no check record: holds %d, checks %d", len(store.holds), len(store.calls))
	}
	if gate.got.RecipientID != "" {
		t.Fatal("screening must not run for a refused transfer")
	}
}

func TestCheckTransferTo_TravelRecordedThenNormalRulesApply(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	tr := &fakeTravel{}
	svc.Travel = tr

	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"},
		Beneficiary{RecipientID: "r1", Name: " Almaz ", Account: "telebirr:911"})
	if err != nil || res.Outcome != OutcomeApproved {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if tr.calls != 1 || tr.got.Name != " Almaz " || tr.got.Account != "telebirr:911" {
		t.Fatalf("travel got %+v (%d calls)", tr.got, tr.calls)
	}

	// Still held for review above the amount threshold, after its record is made.
	res, err = svc.CheckTransferTo(context.Background(), "t2", "u1", Money{AmountMinorUnits: 200_000, Currency: "EUR"},
		Beneficiary{RecipientID: "r1", Name: "Almaz", Account: "telebirr:911"})
	if err != nil || res.Outcome != OutcomeHeld || tr.calls != 2 {
		t.Fatalf("result = %+v, %v (travel calls %d)", res, err, tr.calls)
	}
}

func TestCheckTransferTo_NoPayoutAccountMeansNoTravelRecord(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	tr := &fakeTravel{err: errors.New("must not be called")}
	svc.Travel = tr
	// Savings moves have no third-party beneficiary.
	res, err := svc.CheckTransfer(context.Background(), "m1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"})
	if err != nil || res.Outcome != OutcomeApproved || tr.calls != 0 {
		t.Fatalf("result = %+v, %v (travel calls %d)", res, err, tr.calls)
	}
}

// A failure to record is an error (the saga retries), never an approval.
func TestCheckTransferTo_TravelFailureIsNotApproval(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	svc.Travel = &fakeTravel{err: errors.New("db down")}
	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 100, Currency: "EUR"},
		Beneficiary{RecipientID: "r1", Name: "A", Account: "telebirr:9"})
	if err == nil || res.Outcome == OutcomeApproved || len(store.calls) != 0 {
		t.Fatalf("result = %+v, %v", res, err)
	}
}

type fakeLimits struct {
	v     limits.Verdict
	err   error
	calls int
}

func (f *fakeLimits) Check(context.Context, string, string, int64, string, string) (limits.Verdict, error) {
	f.calls++
	return f.v, f.err
}

func TestCheckTransferTo_OverLimitIsRefusedBeforeScreeningAndRecording(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	gate := &fakeGate{}
	svc.Parties = gate
	svc.Limits = &fakeLimits{v: limits.Verdict{Code: limits.CodeDaily, Reason: "over your daily limit"}}

	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"}, Beneficiary{RecipientID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != OutcomeRefused || res.RefusalCode != limits.CodeDaily || res.PlainLanguageReason != "over your daily limit" {
		t.Fatalf("result = %+v", res)
	}
	if len(store.holds) != 0 || len(store.calls) != 0 || gate.got.RecipientID != "" {
		t.Fatal("a limit refusal must hold, record and screen nothing")
	}
}

func TestCheckTransferTo_LimitsThatCannotDecideFailTheCheck(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	svc.Limits = &fakeLimits{err: errors.New("db down")}
	if res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"}, Beneficiary{}); err == nil || res.Outcome == OutcomeApproved {
		t.Fatalf("result = %+v, %v", res, err)
	}
}

func TestCheckTransferTo_WithinLimitsGoesOn(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	svc.Limits = &fakeLimits{v: limits.Verdict{Allowed: true}}
	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"}, Beneficiary{})
	if err != nil || res.Outcome != OutcomeApproved {
		t.Fatalf("result = %+v, %v", res, err)
	}
}

type fakeMonitor struct {
	a   monitoring.Assessment
	err error
	got monitoring.Transfer
}

func (f *fakeMonitor) Assess(_ context.Context, t monitoring.Transfer) (monitoring.Assessment, error) {
	f.got = t
	return f.a, f.err
}

func TestCheckTransferTo_MonitoringHitHoldsWithANeutralReason(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	m := &fakeMonitor{a: monitoring.Assessment{Hold: true, CaseID: "c1", Hits: []monitoring.Hit{{Rule: monitoring.RuleFanIn}}}}
	svc.Monitor = m
	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"}, Beneficiary{Account: "telebirr:9"})
	if err != nil || res.Outcome != OutcomeHeld || res.HoldID == "" || res.PlainLanguageReason != monitoring.Reason {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if m.got.Payee != "telebirr:9" || m.got.UserID != "u1" || m.got.ID != "t1" {
		t.Fatalf("monitor saw %+v", m.got)
	}
}

func TestCheckTransferTo_MonitoringThatCannotDecideFailsTheCheck(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	svc.Monitor = &fakeMonitor{err: errors.New("db down")}
	if res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 5_000, Currency: "EUR"}, Beneficiary{}); err == nil || res.Outcome == OutcomeApproved {
		t.Fatalf("result = %+v, %v", res, err)
	}
}
