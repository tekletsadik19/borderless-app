//go:build temporalrecord

// Records the workflow histories that replay_test.go replays. Run it only
// when the workflow's shape changes on purpose (and the change is guarded
// with workflow.GetVersion), against a Temporal dev server:
//
//	temporal server start-dev --headless --port 17233
//	cd backend/services/transfers
//	TEMPORAL_RECORD_HOSTPORT=localhost:17233 go test -tags temporalrecord -run TestRecordHistories ./internal/saga/
//
// Keep the old files: every history ever recorded must still replay, so a
// deploy can never break a transfer that is already running. Add new files
// next to them (the date in the name says which workflow version made it).
package saga

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/api/temporalproto"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

type recordCompliance struct {
	mu      sync.Mutex
	held    bool
	cleared bool
}

func (c *recordCompliance) CheckTransfer(context.Context, string, string, string, string, Money, string, string, string) (ComplianceCheck, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held {
		return ComplianceCheck{Held: true, HoldID: "hold-1", Reason: "a quick review"}, nil
	}
	return ComplianceCheck{}, nil
}

func (c *recordCompliance) GetTravelInformation(context.Context, string) (TravelInformation, error) {
	return TravelInformation{Band: "BAND_BELOW_THRESHOLD", PayerName: "Payer", PayeeName: "Payee"}, nil
}

func (c *recordCompliance) HoldCleared(context.Context, string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cleared, nil
}

// scenario is one recorded transfer: the fakes its activities talk to, and
// what to do while it runs.
type scenario struct {
	name       string
	activities func() *Activities
	during     func(t *testing.T, c client.Client, workflowID string)
}

func TestRecordHistories(t *testing.T) {
	host := os.Getenv("TEMPORAL_RECORD_HOSTPORT")
	if host == "" {
		t.Skip("TEMPORAL_RECORD_HOSTPORT not set")
	}
	c, err := client.Dial(client.Options{HostPort: host})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	okWallet := func() *fakeWallet {
		return &fakeWallet{hold: WalletResult{Settled: true}, release: WalletResult{Settled: true}}
	}
	base := func(comp ComplianceClient, w *fakeWallet, p *fakePartners) *Activities {
		return &Activities{Quotes: &fakeQuotes{q: testQuote()}, Compliance: comp, Wallet: w, Partners: p, Ledger: newFakeLedger()}
	}
	paid := &fakePartners{payout: PartnerResult{ID: "po-1", Succeeded: true, Simulated: true}}

	scenarios := []scenario{
		{name: "completed", activities: func() *Activities { return base(&recordCompliance{}, okWallet(), paid) }},
		{name: "insufficient_funds", activities: func() *Activities {
			return base(&recordCompliance{}, &fakeWallet{hold: WalletResult{Reason: "INSUFFICIENT_FUNDS"}}, paid)
		}},
		{name: "payout_failed_refunded", activities: func() *Activities {
			return base(&recordCompliance{}, okWallet(), &fakePartners{payout: PartnerResult{ID: "po-2", FailureReason: "PARTNER_UNREACHABLE", Simulated: true}})
		}},
		{name: "compliance_hold_cleared", activities: func() *Activities {
			return base(&recordCompliance{held: true, cleared: true}, okWallet(), paid)
		}},
		{name: "cancelled_during_review", activities: func() *Activities {
			return base(&recordCompliance{held: true}, okWallet(), paid)
		}, during: func(t *testing.T, c client.Client, id string) {
			time.Sleep(2 * time.Second) // let it reach the hold
			h, err := c.UpdateWorkflow(context.Background(), client.UpdateWorkflowOptions{
				WorkflowID: id, UpdateName: UpdateCancel, Args: []any{"changed my mind"}, WaitForStage: client.WorkflowUpdateStageCompleted,
			})
			if err != nil {
				t.Fatal(err)
			}
			var res CancelResult
			if err := h.Get(context.Background(), &res); err != nil || !res.Accepted {
				t.Fatalf("cancel = %+v, %v", res, err)
			}
		}},
	}

	stamp := time.Now().UTC().Format("20060102")
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			queue := "record-" + sc.name + "-" + stamp
			w := worker.New(c, queue, worker.Options{})
			w.RegisterWorkflow(TransferWorkflow)
			w.RegisterActivity(sc.activities())
			if err := w.Start(); err != nil {
				t.Fatal(err)
			}
			defer w.Stop()

			id := "record-" + sc.name + "-" + time.Now().UTC().Format("150405.000000")
			in := testInput
			in.TransferID = id
			run, err := c.ExecuteWorkflow(context.Background(), client.StartWorkflowOptions{ID: id, TaskQueue: queue}, TransferWorkflow, in)
			if err != nil {
				t.Fatal(err)
			}
			if sc.during != nil {
				sc.during(t, c, id)
			}
			var st State
			_ = run.Get(context.Background(), &st) // failures are recorded outcomes too
			t.Logf("%s ended %s", sc.name, st.Status)

			hist := &historypb.History{}
			it := c.GetWorkflowHistory(context.Background(), id, run.GetRunID(), false, 0)
			for it.HasNext() {
				ev, err := it.Next()
				if err != nil {
					t.Fatal(err)
				}
				hist.Events = append(hist.Events, ev)
			}
			raw, err := temporalproto.CustomJSONMarshalOptions{Indent: "  "}.Marshal(hist)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join("testdata", "histories", stamp+"_"+sc.name+".json")
			if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(out, raw, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}
