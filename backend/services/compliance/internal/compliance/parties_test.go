package compliance

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeGate struct {
	check PartyCheck
	err   error
	got   Beneficiary
}

func (g *fakeGate) CheckParties(_ context.Context, _, _ string, b Beneficiary) (PartyCheck, error) {
	g.got = b
	return g.check, g.err
}

func TestCheckTransferTo_ScreeningHoldWinsAndLinksCases(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc := New(store, sequentialIDs(), fixedClock(now))
	gate := &fakeGate{check: PartyCheck{Hold: true, Reason: "review", CaseIDs: []string{"c1"}, ReviewWindow: 24 * time.Hour}}
	svc.Parties = gate

	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 100, Currency: "EUR"},
		Beneficiary{RecipientID: "r1", Name: "Almaz Bekele"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != OutcomeHeld || res.PlainLanguageReason != "review" || !res.EstimatedClearBy.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("result = %+v", res)
	}
	if h := store.holds[res.HoldID]; len(h.ScreeningCaseIDs) != 1 || h.ScreeningCaseIDs[0] != "c1" {
		t.Fatalf("hold = %+v, want linked to case c1", h)
	}
	if gate.got.RecipientID != "r1" || gate.got.Name != "Almaz Bekele" || len(store.calls) != 1 {
		t.Fatalf("gate got %+v, checks recorded %d", gate.got, len(store.calls))
	}
}

func TestCheckTransferTo_ClearPartiesFallThroughToRules(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	svc.Parties = &fakeGate{}
	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 200_000, Currency: "EUR"}, Beneficiary{RecipientID: "r1"})
	if err != nil || res.Outcome != OutcomeHeld {
		t.Fatalf("over the amount threshold must still hold: %+v, %v", res, err)
	}
	res, err = svc.CheckTransferTo(context.Background(), "t2", "u2", Money{AmountMinorUnits: 100, Currency: "EUR"}, Beneficiary{RecipientID: "r1"})
	if err != nil || res.Outcome != OutcomeApproved {
		t.Fatalf("result = %+v, %v", res, err)
	}
}

// Fail closed: a screening error is an error, never an approval.
func TestCheckTransferTo_ScreeningErrorIsNotApproval(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	svc.Parties = &fakeGate{err: errors.New("db down")}
	if _, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 100, Currency: "EUR"}, Beneficiary{}); err == nil {
		t.Fatal("want an error")
	}
	if len(store.calls) != 0 {
		t.Fatal("nothing should be recorded")
	}
}
