package screening

import (
	"context"
	"time"
)

// Locker takes a cluster-wide lock (a Postgres advisory lock in
// production) so that only one replica runs a scheduled job at a time.
type Locker interface {
	// TryLock returns ok=false, without waiting, if another holder has
	// it. unlock must be called when ok.
	TryLock(ctx context.Context, key string) (unlock func(), ok bool, err error)
}

// LockKey is the advisory lock the scheduler holds while it works.
const LockKey = "compliance:screening"

// Scheduler keeps the lists and the daily re-screen current. Every
// replica runs one; the lock lets one of them work per tick.
//
// Each tick it: records the provider's list versions (logging
// StaleMessage for a stale list), re-appends unconfirmed audit records,
// and re-screens, in batches, every customer and beneficiary not yet
// screened today. The daily run is idempotent per subject and UTC day
// (the store refuses a second one) and resumable: a tick that stops
// halfway (provider down, deploy) leaves the rest due for the next.
type Scheduler struct {
	Service *Service
	Locker  Locker
	Every   time.Duration // default 15m
	Batch   int           // subjects per provider call, default 100
}

// Run ticks immediately and then every Every until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	every := s.Every
	if every <= 0 {
		every = 15 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.Service.Logger.Error("screening schedule failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// TickReport is what one tick did.
type TickReport struct {
	Ran        bool // false when another replica holds the lock
	Rescreened int
	Audited    int
}

// Tick runs one round; see Scheduler.
func (s *Scheduler) Tick(ctx context.Context) (TickReport, error) {
	unlock, ok, err := s.Locker.TryLock(ctx, LockKey)
	if err != nil || !ok {
		return TickReport{}, err
	}
	defer unlock()
	rep := TickReport{Ran: true}

	if err := s.Service.RefreshLists(ctx); err != nil {
		// Not fatal for the tick: stale lists are logged and hold
		// payouts; re-screening against the last good index still helps.
		s.Service.Logger.Error("sanctions list refresh failed", "error", err)
	}
	if n, err := s.Service.FlushAudits(ctx); err != nil {
		s.Service.Logger.Error("screening audit flush failed", "flushed", n, "error", err)
	} else {
		rep.Audited = n
	}

	batch := s.Batch
	if batch <= 0 {
		batch = 100
	}
	day := s.Service.now()
	for ctx.Err() == nil {
		n, err := s.Service.RescreenDue(ctx, day, batch)
		rep.Rescreened += n
		if err != nil {
			return rep, err
		}
		if n == 0 {
			break
		}
	}
	if rep.Rescreened > 0 {
		s.Service.Logger.Info("daily sanctions re-screen progressed", "day", day.Format(time.DateOnly), "screened", rep.Rescreened)
	}
	return rep, ctx.Err()
}
