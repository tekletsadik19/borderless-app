package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
)

// MonitoringStore is the Postgres implementation of monitoring.Store.
type MonitoringStore struct {
	pool  *pgxpool.Pool
	vault *piivault.Vault
}

// NewMonitoringStore returns a MonitoringStore.
func NewMonitoringStore(pool *pgxpool.Pool, vault ...*piivault.Vault) *MonitoringStore {
	var v *piivault.Vault
	if len(vault) > 0 {
		v = vault[0]
	}
	return &MonitoringStore{pool: pool, vault: v}
}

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

// FileReport implements monitoring.Store. The report row and closing event
// commit together; a timeout before the commit is therefore safe to retry.
func (s *MonitoringStore) FileReport(ctx context.Context, r monitoring.Report) (monitoring.Report, error) {
	if s.vault == nil {
		return monitoring.Report{}, errors.New("postgres: STR reporting piivault is not configured")
	}
	ciphertext, err := s.vault.Seal(ctx, r.UserID, "str.report", []byte(r.Narrative))
	if err != nil {
		return monitoring.Report{}, fmt.Errorf("postgres: seal STR narrative: %w", err)
	}
	var stored monitoring.Report
	var storedCiphertext []byte
	inserted := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		keyErr := tx.QueryRow(ctx, `
			SELECT id, case_id, user_id, narrative_ciphertext, filed_by, filed_at
			FROM str_reports WHERE idempotency_key = $1
		`, r.IdempotencyKey).Scan(&stored.ID, &stored.CaseID, &stored.UserID, &storedCiphertext, &stored.FiledBy, &stored.FiledAt)
		if keyErr == nil {
			return nil
		}
		if !errors.Is(keyErr, pgx.ErrNoRows) {
			return keyErr
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM str_reports WHERE case_id = $1)`, r.CaseID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return monitoring.ErrReportExists
		}
		var closed bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM aml_case_events WHERE case_id = $1 AND kind = 'CLOSED')
		`, r.CaseID).Scan(&closed); err != nil {
			return err
		}
		if closed {
			return monitoring.ErrCaseClosed
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO str_reports (id, case_id, user_id, idempotency_key, narrative_ciphertext, filed_by, filed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (idempotency_key) DO NOTHING
		`, r.ID, r.CaseID, r.UserID, r.IdempotencyKey, ciphertext, r.FiledBy, r.FiledAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if err := tx.QueryRow(ctx, `
				SELECT id, case_id, user_id, narrative_ciphertext, filed_by, filed_at
				FROM str_reports WHERE idempotency_key = $1
			`, r.IdempotencyKey).Scan(&stored.ID, &stored.CaseID, &stored.UserID, &storedCiphertext, &stored.FiledBy, &stored.FiledAt); err != nil {
				return err
			}
		} else {
			inserted = true
			stored = r
		}
		if !inserted {
			return nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO aml_case_events (case_id, kind, actor, note, disposition, created_at)
			VALUES ($1, 'CLOSED', $2, 'STR filed', 'REPORT_FILED', $3)
		`, r.CaseID, r.FiledBy, r.FiledAt)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "str_reports_case_id_key":
			return monitoring.Report{}, monitoring.ErrReportExists
		case "aml_case_events_closed_once":
			return monitoring.Report{}, monitoring.ErrCaseClosed
		}
	}
	if errors.Is(err, monitoring.ErrReportExists) {
		return monitoring.Report{}, err
	}
	if err != nil {
		return monitoring.Report{}, fmt.Errorf("postgres: file STR: %w", err)
	}
	if inserted {
		return r, nil
	}
	narrative, err := s.vault.Open(ctx, stored.UserID, "str.report", storedCiphertext)
	if err != nil {
		return monitoring.Report{}, fmt.Errorf("postgres: open existing STR narrative: %w", err)
	}
	if stored.CaseID != r.CaseID || stored.UserID != r.UserID || string(narrative) != r.Narrative || stored.FiledBy != r.FiledBy {
		return monitoring.Report{}, monitoring.ErrReportKeyConflict
	}
	return stored, nil
}
