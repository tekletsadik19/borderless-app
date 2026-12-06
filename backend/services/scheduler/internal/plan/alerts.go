package plan

import (
	"context"
	"fmt"
	"log/slog"
)

// Alert is a rate alert.
type Alert struct {
	ID, UserID  string
	TargetRate  float64
	NotifyAbove bool
}

// Hit says whether rate has reached the alert's target.
func (a Alert) Hit(rate float64) bool {
	if a.NotifyAbove {
		return rate >= a.TargetRate
	}
	return rate <= a.TargetRate
}

// AlertStore is the alerts' persistence.
type AlertStore interface {
	ActiveAlerts(ctx context.Context) ([]Alert, error)
	MarkFired(ctx context.Context, id string) error
}

// RateSource gives the current EUR->ETB rate.
type RateSource interface {
	Rate(ctx context.Context) (float64, error)
}

// RateNotifier pushes "your rate is here".
type RateNotifier interface {
	RateReached(ctx context.Context, a Alert, rate float64) error
}

// Alerts evaluates rate alerts.
type Alerts struct {
	Store  AlertStore
	Rates  RateSource
	Notify RateNotifier
	Logger *slog.Logger
}

// Evaluate fires every alert the current rate has reached, and returns how
// many fired. The push goes first and is idempotent on the alert id; the alert
// is only marked fired after it, so a crash in between sends the push again to
// the notifications service, which drops the duplicate, never loses it.
func (a *Alerts) Evaluate(ctx context.Context) (int, error) {
	alerts, err := a.Store.ActiveAlerts(ctx)
	if err != nil || len(alerts) == 0 {
		return 0, err
	}
	rate, err := a.Rates.Rate(ctx)
	if err != nil {
		return 0, fmt.Errorf("current rate: %w", err)
	}
	fired := 0
	for _, al := range alerts {
		if !al.Hit(rate) {
			continue
		}
		if err := a.Notify.RateReached(ctx, al, rate); err != nil {
			a.Logger.Warn("rate alert push failed; will retry", "alert", al.ID, "error", err)
			continue
		}
		if err := a.Store.MarkFired(ctx, al.ID); err != nil {
			return fired, err
		}
		fired++
	}
	return fired, nil
}
