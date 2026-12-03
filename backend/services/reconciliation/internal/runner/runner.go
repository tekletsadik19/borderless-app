// Package runner gathers the three records for a partner and value date,
// runs the matching engine, stores the evidence and reports breaks. It
// also schedules the daily runs.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/reconciliation/internal/postgres"
	"github.com/borderless/backend/services/reconciliation/internal/recon"
)

// BreakMessage is the log message every break is reported with; alerting
// matches on it.
const BreakMessage = "reconciliation break"

// Statement is a partner statement as fetched.
type Statement struct {
	Lines       []recon.StatementLine
	Raw         []byte
	ContentType string
	Simulated   bool
}

// Sources reads the three records.
type Sources interface {
	Statement(ctx context.Context, partnerID string, valueDate time.Time) (Statement, error)
	Instructions(ctx context.Context, partnerID string, from, to time.Time) ([]recon.Instruction, error)
	Bookings(ctx context.Context, partnerID, currency string, from, to time.Time) ([]recon.Booking, error)
}

// Runner runs reconciliations.
type Runner struct {
	Sources Sources
	Store   *postgres.Store
	Logger  *slog.Logger
	Windows recon.Windows
	Now     func() time.Time
	// Lookback is how far before the value date instructions and bookings
	// are read, so a late settlement of an older payout still finds them.
	Lookback time.Duration
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// Run reconciles one partner and value date and stores the result.
func (r *Runner) Run(ctx context.Context, partnerID string, valueDate time.Time) (postgres.Run, []recon.Item, error) {
	day := time.Date(valueDate.Year(), valueDate.Month(), valueDate.Day(), 0, 0, 0, 0, time.UTC)
	now := r.now()
	lookback := r.Lookback
	if lookback <= 0 {
		lookback = 72 * time.Hour
	}
	windows := r.Windows
	if windows == (recon.Windows{}) {
		windows = recon.DefaultWindows
	}

	st, err := r.Sources.Statement(ctx, partnerID, day)
	if err != nil {
		return postgres.Run{}, nil, err
	}
	instructions, err := r.Sources.Instructions(ctx, partnerID, day.Add(-lookback), day.Add(24*time.Hour))
	if err != nil {
		return postgres.Run{}, nil, err
	}
	// Bookings can land after the value date (the saga books after paying
	// and retries for up to a day), so read up to now.
	var bookings []recon.Booking
	for _, cur := range currencies(st.Lines, instructions) {
		b, err := r.Sources.Bookings(ctx, partnerID, cur, day.Add(-lookback), now.Add(time.Minute))
		if err != nil {
			return postgres.Run{}, nil, err
		}
		bookings = append(bookings, b...)
	}

	items := recon.Match(recon.Input{
		ValueDate: day, Statement: st.Lines, Instructions: instructions, Bookings: bookings, Now: now, Windows: windows,
	})
	sum := recon.Summarize(items)
	digest := sha256.Sum256(st.Raw)
	run, err := r.Store.SaveRun(ctx, postgres.Run{
		PartnerID: partnerID, ValueDate: day, StartedAt: now, Summary: sum, MatchRate: sum.MatchRate(), Simulated: st.Simulated,
	}, postgres.Statement{ContentType: st.ContentType, Raw: st.Raw, SHA256: hex.EncodeToString(digest[:])}, items)
	if err != nil {
		return postgres.Run{}, nil, err
	}

	for _, it := range items {
		if it.Status == recon.Break {
			r.Logger.Error(BreakMessage, "partner_id", partnerID, "value_date", day.Format(time.DateOnly), "run_id", run.ID,
				"transfer_id", it.TransferID, "reason", string(it.Reason), "detail", it.Detail, "simulated", st.Simulated)
		}
	}
	r.Logger.Info("reconciliation run", "partner_id", partnerID, "value_date", day.Format(time.DateOnly), "run_id", run.ID,
		"matched", sum.Matched, "pending", sum.Pending, "breaks", sum.Breaks, "match_rate", sum.MatchRate(), "simulated", st.Simulated)
	return run, items, nil
}

// currencies are the payout currencies seen on either side (ETB when
// there is nothing yet, so an all-booked-no-statement day still reads
// the ledger).
func currencies(lines []recon.StatementLine, ins []recon.Instruction) []string {
	set := map[string]bool{}
	for _, l := range lines {
		set[l.Amount.Currency] = true
	}
	for _, i := range ins {
		set[i.Amount.Currency] = true
	}
	if len(set) == 0 {
		set["ETB"] = true
	}
	out := make([]string, 0, len(set))
	for c := range set {
		if c != "" {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// Scheduler runs the daily reconciliations. Every replica runs one; a
// session advisory lock lets one work at a time.
type Scheduler struct {
	Runner   *Runner
	Pool     *pgxpool.Pool
	Partners []string
	Every    time.Duration // default 1h
	// RerunPendingAfter reruns a day whose latest run still had pending
	// items once this much time has passed since it (default 6h).
	RerunPendingAfter time.Duration
}

// Run ticks until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	every := s.Every
	if every <= 0 {
		every = time.Hour
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.Runner.Logger.Error("reconciliation schedule failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick reconciles, for every partner, the last two value dates that have
// no run yet or whose latest run still had pending items and is old enough
// to try again. One partner's failure does not stop the others.
func (s *Scheduler) Tick(ctx context.Context) error {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('reconciliation:schedule'))`).Scan(&got); err != nil {
		return err
	}
	if !got {
		return nil
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('reconciliation:schedule'))`)
	}()

	rerun := s.RerunPendingAfter
	if rerun <= 0 {
		rerun = 6 * time.Hour
	}
	now := s.Runner.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var firstErr error
	for _, partner := range s.Partners {
		for _, back := range []int{2, 1} {
			day := today.AddDate(0, 0, -back)
			latest, err := s.Runner.Store.LatestRun(ctx, partner, day)
			due := err == postgres.ErrNotFound || (err == nil && latest.Summary.Pending > 0 && now.Sub(latest.StartedAt) >= rerun)
			if err != nil && err != postgres.ErrNotFound {
				firstErr = firstNonNil(firstErr, err)
				continue
			}
			if !due {
				continue
			}
			if _, _, err := s.Runner.Run(ctx, partner, day); err != nil {
				s.Runner.Logger.Error("reconciliation run failed", "partner_id", partner, "value_date", day.Format(time.DateOnly), "error", err)
				firstErr = firstNonNil(firstErr, fmt.Errorf("%s %s: %w", partner, day.Format(time.DateOnly), err))
			}
		}
	}
	return firstErr
}

func firstNonNil(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
