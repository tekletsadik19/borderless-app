package plan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Status of a plan.
type Status string

// The plan statuses.
const (
	Active    Status = "ACTIVE"
	Paused    Status = "PAUSED"
	Cancelled Status = "CANCELLED"
)

// Plan is one recurring transfer.
type Plan struct {
	ID, UserID, RecipientID string
	AmountMinor             int64
	Currency                string
	Frequency               Frequency
	AnchorDay               int
	Purpose                 string
	Status                  Status
	NextRunAt               time.Time
	Attempts                int
	ConsecutiveSkips        int
	PausedReason            string
	IdempotencyKey          string
}

// Outcome of one occurrence.
type Outcome string

// The outcomes.
const (
	Done    Outcome = "DONE"
	Skipped Outcome = "SKIPPED"
)

// Policy limits. A plan that fails to start three periods in a row pauses
// itself and tells the person; a transient failure is retried with backoff and
// gives up after MaxAttempts; an occurrence more than MaxLate overdue is
// skipped, not sent: a transfer meant for Tuesday must not leave on Friday.
const (
	MaxAttempts     = 5
	PauseAfterSkips = 3
	MaxLate         = 24 * time.Hour
	Lease           = 5 * time.Minute
)

// ErrRefused is a business refusal that will not change on retry (not enough
// money, recipient removed, limit reached). Reason is shown to the person.
type ErrRefused struct{ Reason string }

func (e ErrRefused) Error() string { return "refused: " + e.Reason }

// Store is the plans' persistence.
type Store interface {
	// ClaimDue leases up to limit due, active plans so no other replica takes them.
	ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]Plan, error)
	// Complete records the occurrence and advances the plan, once: it does
	// nothing if the plan has already moved past scheduledFor.
	Complete(ctx context.Context, p Plan, scheduledFor time.Time, o Outcome, transferID, reason string, next time.Time, pauseReason string) error
	// Retry keeps the plan due, with a delay.
	Retry(ctx context.Context, p Plan, delay time.Duration, now time.Time) error
}

// Executor places the transfer for one occurrence, as the plan's owner.
type Executor interface {
	// Place must be idempotent on key. It returns ErrRefused for a final no.
	Place(ctx context.Context, p Plan, key string) (transferID string, err error)
}

// Notifier tells the person a recurring transfer was skipped. Best effort.
type Notifier interface {
	Skipped(ctx context.Context, p Plan, scheduledFor time.Time, reason string) error
}

// Runner runs due plans.
type Runner struct {
	Store    Store
	Exec     Executor
	Notify   Notifier
	Now      func() time.Time
	Logger   *slog.Logger
	BatchMax int
}

// OccurrenceKey is the idempotency key of one occurrence: the same plan and
// period always produce the same key, so a transfer is created once.
func OccurrenceKey(planID string, scheduledFor time.Time) string {
	return fmt.Sprintf("plan:%s:%s", planID, scheduledFor.UTC().Format(time.RFC3339))
}

// RunDue runs every due plan once and returns how many occurrences finished.
func (r *Runner) RunDue(ctx context.Context) (int, error) {
	now := r.Now()
	limit := r.BatchMax
	if limit == 0 {
		limit = 50
	}
	plans, err := r.Store.ClaimDue(ctx, now, Lease, limit)
	if err != nil {
		return 0, err
	}
	finished := 0
	for _, p := range plans {
		done, err := r.runOne(ctx, p, now)
		if err != nil {
			r.Logger.Error("plan occurrence failed", "plan", p.ID, "error", err)
			continue
		}
		if done {
			finished++
		}
	}
	return finished, nil
}

func (r *Runner) runOne(ctx context.Context, p Plan, now time.Time) (bool, error) {
	scheduled := p.NextRunAt
	next, err := NextAfter(scheduled, now, p.Frequency, p.AnchorDay)
	if err != nil {
		return false, err
	}
	if now.Sub(scheduled) > MaxLate {
		return true, r.finish(ctx, p, scheduled, Skipped, "", "this payment was missed and was not sent late", next)
	}
	id, err := r.Exec.Place(ctx, p, OccurrenceKey(p.ID, scheduled))
	var refused ErrRefused
	switch {
	case err == nil:
		return true, r.finish(ctx, p, scheduled, Done, id, "", next)
	case errors.As(err, &refused):
		return true, r.finish(ctx, p, scheduled, Skipped, "", refused.Reason, next)
	case p.Attempts+1 >= MaxAttempts:
		return true, r.finish(ctx, p, scheduled, Skipped, "", "the service was unavailable", next)
	default:
		delay := time.Duration(1<<p.Attempts) * time.Minute
		return false, r.Store.Retry(ctx, p, delay, now)
	}
}

func (r *Runner) finish(ctx context.Context, p Plan, scheduled time.Time, o Outcome, transferID, reason string, next time.Time) error {
	pause := ""
	if o == Skipped && p.ConsecutiveSkips+1 >= PauseAfterSkips {
		pause = fmt.Sprintf("paused after %d skipped payments in a row", PauseAfterSkips)
	}
	if err := r.Store.Complete(ctx, p, scheduled, o, transferID, reason, next, pause); err != nil {
		return err
	}
	if o == Skipped && r.Notify != nil {
		if err := r.Notify.Skipped(ctx, p, scheduled, reason); err != nil {
			r.Logger.Warn("skip notification not sent", "plan", p.ID, "error", err)
		}
	}
	return nil
}
