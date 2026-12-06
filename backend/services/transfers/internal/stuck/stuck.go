// Package stuck finds transfers that have sat in one saga step for longer
// than that step should take, and escalates them.
//
// Nothing in the saga is allowed to hang for ever (the payout step gives up
// and refunds after two hours), so a stuck transfer is one that is slow, not
// lost. The watchdog is outside the workflow on purpose: it reads Temporal's
// visibility and history, so adding or changing a limit never touches a
// running workflow's history and cannot break replay.
//
// "How long in this step" is the time since the workflow's last history
// event: a step's activity retries inside Temporal without writing events, so
// the last event is when the step began.
package stuck

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/borderless/backend/services/transfers/internal/saga"
)

// Limits is how long each step may take before the transfer counts as stuck.
// Review is long: a compliance hold is cleared by a person (the sender is told
// a review takes about two hours).
var Limits = map[saga.Status]time.Duration{
	saga.StatusQuoteReserved:    2 * time.Minute,
	saga.StatusComplianceReview: 6 * time.Hour,
	saga.StatusPayInPending:     5 * time.Minute,
	saga.StatusPayInSettled:     5 * time.Minute,
	saga.StatusPayoutPending:    15 * time.Minute,
}

// Execution is a running transfer.
type Execution struct {
	TransferID string
	UserID     string
	Status     saga.Status
	// StepStartedAt is the time of the workflow's last history event.
	StepStartedAt time.Time
}

// Source lists the running transfers.
type Source interface {
	Running(ctx context.Context, limit int) ([]Execution, error)
}

// Stuck is a transfer over its step's limit.
type Stuck struct {
	TransferID string
	UserID     string
	Status     saga.Status
	StuckFor   time.Duration // time in the step
	Limit      time.Duration
}

// MaxScan bounds one scan: each running transfer costs a query and a history read.
const MaxScan = 500

// Watchdog scans on a timer and keeps the latest result.
type Watchdog struct {
	Source Source
	Now    func() time.Time
	Logger *slog.Logger
	// Escalate is called once for each transfer when it first becomes stuck
	// (a metric, a page). Optional.
	Escalate func(Stuck)

	mu       sync.Mutex
	latest   []Stuck
	reported map[string]bool
}

// Scan finds the stuck transfers now, escalates new ones and remembers the
// result for Latest.
func (w *Watchdog) Scan(ctx context.Context) ([]Stuck, error) {
	running, err := w.Source.Running(ctx, MaxScan)
	if err != nil {
		return nil, fmt.Errorf("stuck: list running transfers: %w", err)
	}
	now := w.Now()
	var found []Stuck
	for _, e := range running {
		limit, watched := Limits[e.Status]
		if !watched {
			continue
		}
		if took := now.Sub(e.StepStartedAt); took > limit {
			found = append(found, Stuck{TransferID: e.TransferID, UserID: e.UserID, Status: e.Status, StuckFor: took, Limit: limit})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].StuckFor > found[j].StuckFor })

	w.mu.Lock()
	if w.reported == nil {
		w.reported = map[string]bool{}
	}
	var fresh []Stuck
	now2 := map[string]bool{}
	for _, s := range found {
		now2[s.TransferID] = true
		if !w.reported[s.TransferID] {
			fresh = append(fresh, s)
		}
	}
	w.reported = now2 // a transfer that recovers and sticks again is escalated again
	w.latest = found
	w.mu.Unlock()

	for _, s := range fresh {
		if w.Logger != nil {
			w.Logger.ErrorContext(ctx, "transfer stuck", "transfer_id", s.TransferID, "status", string(s.Status),
				"stuck_for", s.StuckFor.Round(time.Second).String(), "limit", s.Limit.String())
		}
		if w.Escalate != nil {
			w.Escalate(s)
		}
	}
	return found, nil
}

// Latest is the result of the last scan, longest-stuck first.
func (w *Watchdog) Latest() []Stuck {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]Stuck(nil), w.latest...)
}

// Run scans immediately and then every interval until ctx ends. A failed scan
// is logged and tried again; it never stops the service.
func (w *Watchdog) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, err := w.Scan(ctx); err != nil && w.Logger != nil {
			w.Logger.ErrorContext(ctx, "stuck-transfer scan failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
