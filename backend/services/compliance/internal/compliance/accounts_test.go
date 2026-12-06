package compliance

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeAccounts struct {
	closed bool
	err    error
}

func (f fakeAccounts) Restricted(context.Context, string) (bool, error) { return f.closed, f.err }

func TestCheckTransferTo_ClosedAccountCannotSend(t *testing.T) {
	store := newFakeStore()
	svc := New(store, sequentialIDs(), fixedClock(time.Now()))
	svc.Accounts = fakeAccounts{closed: true}
	res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 100, Currency: "EUR"}, Beneficiary{})
	if err != nil || res.Outcome != OutcomeRefused || res.RefusalCode != "ACCOUNT_CLOSED" || len(store.calls) != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestCheckTransferTo_UnknownAccountStatusFailsTheCheck(t *testing.T) {
	svc := New(newFakeStore(), sequentialIDs(), fixedClock(time.Now()))
	svc.Accounts = fakeAccounts{err: errors.New("db down")}
	if res, err := svc.CheckTransferTo(context.Background(), "t1", "u1", Money{AmountMinorUnits: 100, Currency: "EUR"}, Beneficiary{}); err == nil || res.Outcome == OutcomeApproved {
		t.Fatalf("%+v, %v", res, err)
	}
}
