package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/compliance/internal/monitoring"
)

// MonitoringStore is the Postgres implementation of monitoring.Store.
type MonitoringStore struct{ pool *pgxpool.Pool }

// NewMonitoringStore returns a MonitoringStore.
func NewMonitoringStore(pool *pgxpool.Pool) *MonitoringStore { return &MonitoringStore{pool: pool} }

var _ monitoring.Store = (*MonitoringStore)(nil)

// RecordEvent implements monitoring.Store.
func (s *MonitoringStore) RecordEvent(ctx context.Context, t monitoring.Transfer, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO monitoring_events (transfer_id, user_id, amount_minor_units, currency, payee, created_at)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (transfer_id) DO NOTHING
	`, t.ID, t.UserID, t.AmountMinor, t.Currency, t.Payee, now)
	if err != nil {
		return fmt.Errorf("postgres: record monitoring event: %w", err)
	}
	return nil
}

// Facts implements monitoring.Store.
func (s *MonitoringStore) Facts(ctx context.Context, t monitoring.Transfer, now time.Time) (monitoring.Facts, error) {
	f := monitoring.Facts{Now: now, Transfer: t}
	rows, err := s.pool.Query(ctx, `
		SELECT transfer_id, amount_minor_units, payee, created_at FROM monitoring_events
		WHERE user_id = $1 AND transfer_id <> $2 AND created_at >= $3 ORDER BY created_at
	`, t.UserID, t.ID, now.Add(-72*time.Hour))
	if err != nil {
		return f, fmt.Errorf("postgres: monitoring recent: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e monitoring.Event
		if err := rows.Scan(&e.TransferID, &e.AmountMinor, &e.Payee, &e.At); err != nil {
			return f, fmt.Errorf("postgres: monitoring recent: %w", err)
		}
		f.Recent = append(f.Recent, e)
	}
	if err := rows.Err(); err != nil {
		return f, fmt.Errorf("postgres: monitoring recent: %w", err)
	}

	if t.Payee != "" {
		if err := s.pool.QueryRow(ctx, `
			SELECT count(DISTINCT user_id) FILTER (WHERE user_id <> $2 AND created_at >= $3),
			       COALESCE(bool_or(user_id = $2), false)
			FROM monitoring_events WHERE payee = $1 AND transfer_id <> $4
		`, t.Payee, t.UserID, now.Add(-7*24*time.Hour), t.ID).Scan(&f.SendersToPayee, &f.PayeeKnown); err != nil {
			return f, fmt.Errorf("postgres: monitoring payee: %w", err)
		}
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM aml_cases WHERE user_id = $1 AND transfer_id <> $2 AND opened_at >= $3
	`, t.UserID, t.ID, now.Add(-90*24*time.Hour)).Scan(&f.PriorCases); err != nil {
		return f, fmt.Errorf("postgres: monitoring cases: %w", err)
	}
	return f, nil
}

// OpenCase implements monitoring.Store: a transfer has one case.
func (s *MonitoringStore) OpenCase(ctx context.Context, c monitoring.Case) (monitoring.Case, error) {
	hits, err := json.Marshal(c.Hits)
	if err != nil {
		return monitoring.Case{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO aml_cases (id, transfer_id, user_id, score, hits, opened_at, due_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (transfer_id) DO NOTHING
		`, c.ID, c.TransferID, c.UserID, c.Score, hits, c.OpenedAt, c.DueAt)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO aml_case_events (case_id, kind, actor, created_at) VALUES ($1, 'OPENED', 'system', $2)
		`, c.ID, c.OpenedAt)
		return err
	})
	if err != nil {
		return monitoring.Case{}, fmt.Errorf("postgres: open case: %w", err)
	}
	var stored monitoring.Case
	var raw []byte
	if err := s.pool.QueryRow(ctx, `
		SELECT id, transfer_id, user_id, score, hits, opened_at, due_at FROM aml_cases WHERE transfer_id = $1
	`, c.TransferID).Scan(&stored.ID, &stored.TransferID, &stored.UserID, &stored.Score, &raw, &stored.OpenedAt, &stored.DueAt); err != nil {
		return monitoring.Case{}, fmt.Errorf("postgres: read case: %w", err)
	}
	if err := json.Unmarshal(raw, &stored.Hits); err != nil {
		return monitoring.Case{}, err
	}
	return stored, nil
}

// GetCase implements monitoring.Store.
func (s *MonitoringStore) GetCase(ctx context.Context, id string) (monitoring.Case, bool, error) {
	var c monitoring.Case
	var raw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, transfer_id, user_id, score, hits, opened_at, due_at FROM aml_cases WHERE id = $1
	`, id).Scan(&c.ID, &c.TransferID, &c.UserID, &c.Score, &raw, &c.OpenedAt, &c.DueAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return monitoring.Case{}, false, nil
	}
	if err != nil {
		return monitoring.Case{}, false, fmt.Errorf("postgres: get case: %w", err)
	}
	if err := json.Unmarshal(raw, &c.Hits); err != nil {
		return monitoring.Case{}, false, err
	}
	return c, true, nil
}

// AddCaseEvent implements monitoring.Store. Closing twice conflicts on the
// one-close index, so two reviewers cannot both close a case.
func (s *MonitoringStore) AddCaseEvent(ctx context.Context, e monitoring.CaseEvent) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO aml_case_events (case_id, kind, actor, note, disposition, created_at) VALUES ($1, $2, $3, $4, $5, $6)
	`, e.CaseID, e.Kind, e.Actor, e.Note, string(e.Disposition), e.At)
	if err != nil {
		return fmt.Errorf("postgres: add case event: %w", err)
	}
	return nil
}

// CaseEvents implements monitoring.Store.
func (s *MonitoringStore) CaseEvents(ctx context.Context, caseID string) ([]monitoring.CaseEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, actor, note, disposition, created_at FROM aml_case_events WHERE case_id = $1 ORDER BY id
	`, caseID)
	if err != nil {
		return nil, fmt.Errorf("postgres: case events: %w", err)
	}
	defer rows.Close()
	var out []monitoring.CaseEvent
	for rows.Next() {
		e := monitoring.CaseEvent{CaseID: caseID}
		var d string
		if err := rows.Scan(&e.Kind, &e.Actor, &e.Note, &d, &e.At); err != nil {
			return nil, fmt.Errorf("postgres: case events: %w", err)
		}
		e.Disposition = monitoring.Disposition(d)
		out = append(out, e)
	}
	return out, rows.Err()
}
