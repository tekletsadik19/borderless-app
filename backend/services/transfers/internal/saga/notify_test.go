package saga

import (
	"context"
	"errors"
	"testing"

	"go.temporal.io/sdk/testsuite"
)

type fakeNotifier struct {
	calls []string
	err   error
}

func (f *fakeNotifier) Notify(_ context.Context, eventID, userID, kind string, params map[string]string) error {
	f.calls = append(f.calls, eventID+"|"+userID+"|"+kind+"|"+params["recipient"])
	return f.err
}

func runActivity(t *testing.T, a *Activities, fn interface{}, in Input) error {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	env.RegisterActivity(a)
	_, err := env.ExecuteActivity(fn, in)
	return err
}

func TestOutcomeActivitiesNotify(t *testing.T) {
	n := &fakeNotifier{}
	a := &Activities{Notifier: n}
	in := Input{TransferID: "t1", UserID: "u1", RecipientName: "Tigist"}
	if err := runActivity(t, a, a.EmitTransferCompletedEvent, in); err != nil {
		t.Fatal(err)
	}
	if err := runActivity(t, a, a.EmitTransferFailedEvent, in); err != nil {
		t.Fatal(err)
	}
	want := []string{"t1:TRANSFER_COMPLETED|u1|TRANSFER_COMPLETED|Tigist", "t1:TRANSFER_FAILED|u1|TRANSFER_FAILED|Tigist"}
	if len(n.calls) != 2 || n.calls[0] != want[0] || n.calls[1] != want[1] {
		t.Fatalf("calls = %v", n.calls)
	}
}

// A broken notifier never fails the activity: the transfer is already over.
func TestNotifierFailureIsSwallowed(t *testing.T) {
	a := &Activities{Notifier: &fakeNotifier{err: errors.New("down")}}
	if err := runActivity(t, a, a.EmitTransferCompletedEvent, Input{TransferID: "t2", UserID: "u"}); err != nil {
		t.Fatalf("activity failed: %v", err)
	}
	// and no notifier at all is fine too
	b := &Activities{}
	if err := runActivity(t, b, b.EmitTransferFailedEvent, Input{TransferID: "t3"}); err != nil {
		t.Fatal(err)
	}
}
