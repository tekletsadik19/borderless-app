package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/scheduler/internal/plan"
)

// ErrNotFound is returned when a plan or alert is not the caller's.
var ErrNotFound = errors.New("not found")

// Store implements plan.Store and plan.AlertStore, plus what the API needs.
type Store struct{ Pool *pgxpool.Pool }

var (
	_ plan.Store      = (*Store)(nil)
	_ plan.AlertStore = (*Store)(nil)
)

const planCols = `id, user_id, recipient_id, amount_minor, currency, frequency, anchor_day, purpose, status,
	next_run_at, attempts, consecutive_skips, paused_reason, idempotency_key`

func scanPlan(row pgx.Row) (plan.Plan, error) {
	var p plan.Plan
	var f, st string
	err := row.Scan(&p.ID, &p.UserID, &p.RecipientID, &p.AmountMinor, &p.Currency, &f, &p.AnchorDay, &p.Purpose, &st,
		&p.NextRunAt, &p.Attempts, &p.ConsecutiveSkips, &p.PausedReason, &p.IdempotencyKey)
	p.Frequency, p.Status = plan.Frequency(f), plan.Status(st)
	return p, err
}

// CreatePlan stores a plan; the same (user, idempotency key) returns the
// plan already stored.
func (s *Store) CreatePlan(ctx context.Context, p plan.Plan) (plan.Plan, error) {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO plans (user_id, recipient_id, amount_minor, currency, frequency, anchor_day, purpose, status, next_run_at, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'ACTIVE',$8,$9)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING`,
		p.UserID, p.RecipientID, p.AmountMinor, p.Currency, string(p.Frequency), p.AnchorDay, p.Purpose, p.NextRunAt, p.IdempotencyKey)
	if err != nil {
		return plan.Plan{}, err
	}
	return scanPlan(s.Pool.QueryRow(ctx, `SELECT `+planCols+` FROM plans WHERE user_id=$1 AND idempotency_key=$2`, p.UserID, p.IdempotencyKey))
}

// ListPlans returns the user's plans that are not cancelled, newest first.
func (s *Store) ListPlans(ctx context.Context, user string) ([]plan.Plan, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+planCols+` FROM plans WHERE user_id=$1 AND status <> 'CANCELLED' ORDER BY created_at DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []plan.Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetStatus moves the user's plan to a new status. Resuming sets the next run
// to next, so missed periods are not back-filled. Cancelled is final.
func (s *Store) SetStatus(ctx context.Context, user, id string, to plan.Status, next time.Time) (plan.Plan, error) {
	row := s.Pool.QueryRow(ctx, `
		UPDATE plans SET status=$3,
			next_run_at = CASE WHEN $3='ACTIVE' THEN $4 ELSE next_run_at END,
			paused_reason = CASE WHEN $3='ACTIVE' THEN '' ELSE paused_reason END,
			consecutive_skips = CASE WHEN $3='ACTIVE' THEN 0 ELSE consecutive_skips END,
			attempts = 0, claimed_until = NULL
		WHERE id=$1 AND user_id=$2 AND status <> 'CANCELLED'
		RETURNING `+planCols, id, user, string(to), next)
	p, err := scanPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return plan.Plan{}, ErrNotFound
	}
	return p, err
}

// GetPlan returns one of the user's plans.
func (s *Store) GetPlan(ctx context.Context, user, id string) (plan.Plan, error) {
	p, err := scanPlan(s.Pool.QueryRow(ctx, `SELECT `+planCols+` FROM plans WHERE id=$1 AND user_id=$2`, id, user))
	if errors.Is(err, pgx.ErrNoRows) {
		return plan.Plan{}, ErrNotFound
	}
	return p, err
}

// ClaimDue leases due plans.
func (s *Store) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]plan.Plan, error) {
	rows, err := s.Pool.Query(ctx, `
		UPDATE plans SET claimed_until = $1
		WHERE id IN (
			SELECT id FROM plans
			WHERE status='ACTIVE' AND next_run_at <= $2 AND (claimed_until IS NULL OR claimed_until <= $2)
			ORDER BY next_run_at LIMIT $3 FOR UPDATE SKIP LOCKED)
		RETURNING `+planCols, now.Add(lease), now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []plan.Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Complete records the occurrence and advances the plan in one transaction.
// The plan only moves if it is still at scheduledFor, so two replicas or a
// replay cannot advance it twice.
func (s *Store) Complete(ctx context.Context, p plan.Plan, scheduledFor time.Time, o plan.Outcome, transferID, reason string, next time.Time, pauseReason string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO occurrences (plan_id, scheduled_for, outcome, transfer_id, reason)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, p.ID, scheduledFor, string(o), transferID, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE plans SET next_run_at=$3, attempts=0, claimed_until=NULL,
			consecutive_skips = CASE WHEN $4='DONE' THEN 0 ELSE consecutive_skips + 1 END,
			status = CASE WHEN $5 <> '' THEN 'PAUSED' ELSE status END,
			paused_reason = CASE WHEN $5 <> '' THEN $5 ELSE paused_reason END
		WHERE id=$1 AND next_run_at=$2 AND status='ACTIVE'`,
		p.ID, scheduledFor, next, string(o), pauseReason); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Retry keeps the plan due after a delay.
func (s *Store) Retry(ctx context.Context, p plan.Plan, delay time.Duration, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE plans SET attempts = attempts + 1, claimed_until = $2 WHERE id=$1`, p.ID, now.Add(delay))
	return err
}

// OccurrenceTransfer returns the transfer recorded for a period, for tests and support.
func (s *Store) OccurrenceTransfer(ctx context.Context, planID string, scheduledFor time.Time) (string, string, error) {
	var tid, outcome string
	err := s.Pool.QueryRow(ctx, `SELECT transfer_id, outcome FROM occurrences WHERE plan_id=$1 AND scheduled_for=$2`, planID, scheduledFor).Scan(&tid, &outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return tid, outcome, err
}

// Alert is a rate alert as the API shows it.
type Alert struct {
	plan.Alert
	Fired bool
}

// CreateAlert stores an active alert.
func (s *Store) CreateAlert(ctx context.Context, user string, target float64, above bool) (Alert, error) {
	a := Alert{Alert: plan.Alert{UserID: user, TargetRate: target, NotifyAbove: above}}
	err := s.Pool.QueryRow(ctx, `INSERT INTO rate_alerts (user_id, target_rate, notify_when_above, status) VALUES ($1,$2,$3,'ACTIVE') RETURNING id`,
		user, target, above).Scan(&a.ID)
	return a, err
}

// ListAlerts returns the user's alerts that are not deleted.
func (s *Store) ListAlerts(ctx context.Context, user string) ([]Alert, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, user_id, target_rate, notify_when_above, status='FIRED' FROM rate_alerts WHERE user_id=$1 AND status <> 'DELETED' ORDER BY created_at DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.UserID, &a.TargetRate, &a.NotifyAbove, &a.Fired); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAlert removes the user's alert.
func (s *Store) DeleteAlert(ctx context.Context, user, id string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE rate_alerts SET status='DELETED' WHERE id=$1 AND user_id=$2 AND status <> 'DELETED'`, id, user)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveAlerts implements plan.AlertStore.
func (s *Store) ActiveAlerts(ctx context.Context) ([]plan.Alert, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, user_id, target_rate, notify_when_above FROM rate_alerts WHERE status='ACTIVE'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []plan.Alert
	for rows.Next() {
		var a plan.Alert
		if err := rows.Scan(&a.ID, &a.UserID, &a.TargetRate, &a.NotifyAbove); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// MarkFired implements plan.AlertStore; firing twice is harmless.
func (s *Store) MarkFired(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE rate_alerts SET status='FIRED', fired_at=now() WHERE id=$1 AND status='ACTIVE'`, id)
	return err
}
