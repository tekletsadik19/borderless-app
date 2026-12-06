package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/compliance/internal/compliance"
)

// Store is the Postgres-backed implementation of compliance.Store.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store backed by the given pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

var _ compliance.Store = (*Store)(nil)

// RecordCheck implements compliance.Store.
func (s *Store) RecordCheck(ctx context.Context, transferID, userID string, amount compliance.Money, outcome compliance.Outcome) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO transfer_checks (id, transfer_id, user_id, amount_minor_units, currency, outcome)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, uuid.NewString(), transferID, userID, amount.AmountMinorUnits, amount.Currency, string(outcome))
	if err != nil {
		return fmt.Errorf("postgres: record check: %w", err)
	}
	return nil
}

// RecentStats implements compliance.Store.
func (s *Store) RecentStats(ctx context.Context, userID string, since time.Time) (compliance.Stats, error) {
	var stats compliance.Stats
	err := s.pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(sum(amount_minor_units), 0)
		FROM transfer_checks WHERE user_id = $1 AND created_at >= $2
	`, userID, since).Scan(&stats.Count, &stats.TotalMinorUnits)
	if err != nil {
		return compliance.Stats{}, fmt.Errorf("postgres: recent stats: %w", err)
	}
	return stats, nil
}

// CreateHold implements compliance.Store. A hold row is never changed
// after this insert; h.Outcome is not stored — a hold is HELD until a
// row in hold_decisions says otherwise.
func (s *Store) CreateHold(ctx context.Context, h compliance.Hold) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO holds (id, transfer_id, user_id, reason, created_at, estimated_clear_by)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, h.ID, h.TransferID, h.UserID, h.Reason, h.CreatedAt, h.EstimatedClearBy); err != nil {
			return err
		}
		for _, caseID := range h.ScreeningCaseIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO hold_screening_cases (hold_id, case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING
			`, h.ID, caseID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("postgres: create hold: %w", err)
	}
	return nil
}

// GetHold implements compliance.Store.
func (s *Store) GetHold(ctx context.Context, id string) (compliance.Hold, bool, error) {
	h, err := s.scanOne(ctx, `
		SELECT h.id, h.transfer_id, h.user_id, COALESCE(d.outcome, 'HELD'), h.reason, h.created_at,
		       h.estimated_clear_by, d.decided_at, COALESCE(d.decided_by, '')
		FROM holds h LEFT JOIN hold_decisions d ON d.hold_id = h.id
		WHERE h.id = $1
	`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return compliance.Hold{}, false, nil
	}
	if err != nil {
		return compliance.Hold{}, false, err
	}
	return h, true, nil
}

// ClearHold implements compliance.Store by appending the hold's one
// decision row. hold_decisions' primary key makes it atomic: a hold
// that is already cleared conflicts and inserts nothing, and a hold
// that does not exist selects nothing — both are "not clearable". A
// hold raised by a screening case selects nothing either while any of
// its cases lacks a FALSE_POSITIVE decision (ErrHoldUnderScreeningReview).
func (s *Store) ClearHold(ctx context.Context, id, clearedBy string, clearedAt time.Time) (compliance.Hold, error) {
	if _, err := uuid.Parse(id); err != nil {
		return compliance.Hold{}, compliance.ErrHoldNotClearable
	}
	var underReview bool
	if err := s.pool.QueryRow(ctx, `SELECT `+unresolvedScreeningCond, id).Scan(&underReview); err != nil {
		return compliance.Hold{}, fmt.Errorf("postgres: clear hold: %w", err)
	}
	if underReview {
		return compliance.Hold{}, compliance.ErrHoldUnderScreeningReview
	}
	h, err := s.scanOne(ctx, `
		WITH decided AS (
			INSERT INTO hold_decisions (hold_id, outcome, decided_by, decided_at)
			SELECT id, 'APPROVED', $3, $2 FROM holds WHERE id = $1
			  AND NOT `+unresolvedScreeningCond+`
			ON CONFLICT (hold_id) DO NOTHING
			RETURNING hold_id, outcome, decided_by, decided_at
		)
		SELECT h.id, h.transfer_id, h.user_id, d.outcome, h.reason, h.created_at,
		       h.estimated_clear_by, d.decided_at, d.decided_by
		FROM holds h JOIN decided d ON d.hold_id = h.id
	`, id, clearedAt, clearedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return compliance.Hold{}, compliance.ErrHoldNotClearable
	}
	if err != nil {
		return compliance.Hold{}, err
	}
	return h, nil
}

// unresolvedScreeningCond is true when hold $1 is linked to a screening
// case without a FALSE_POSITIVE decision.
const unresolvedScreeningCond = `EXISTS (
	SELECT 1 FROM hold_screening_cases l
	LEFT JOIN screening_case_decisions d ON d.case_id = l.case_id
	WHERE l.hold_id = $1 AND d.decision IS DISTINCT FROM 'FALSE_POSITIVE')`

func (s *Store) scanOne(ctx context.Context, sql string, args ...any) (compliance.Hold, error) {
	var h compliance.Hold
	err := s.pool.QueryRow(ctx, sql, args...).Scan(
		&h.ID, &h.TransferID, &h.UserID, &h.Outcome, &h.Reason, &h.CreatedAt, &h.EstimatedClearBy, &h.ClearedAt, &h.ClearedBy,
	)
	if err != nil {
		return compliance.Hold{}, fmt.Errorf("postgres: scan hold: %w", err)
	}
	return h, nil
}

// OpenHolds implements compliance.Store: holds with no decision row.
func (s *Store) OpenHolds(ctx context.Context, userID string, limit int) ([]compliance.Hold, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT h.id, h.transfer_id, h.user_id, 'HELD', h.reason, h.created_at, h.estimated_clear_by, NULL::timestamptz, ''
		FROM holds h
		WHERE NOT EXISTS (SELECT 1 FROM hold_decisions d WHERE d.hold_id = h.id)
		  AND ($1 = '' OR h.user_id = $1)
		ORDER BY h.created_at, h.id
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: open holds: %w", err)
	}
	defer rows.Close()
	var out []compliance.Hold
	for rows.Next() {
		var h compliance.Hold
		if err := rows.Scan(&h.ID, &h.TransferID, &h.UserID, &h.Outcome, &h.Reason, &h.CreatedAt, &h.EstimatedClearBy, &h.ClearedAt, &h.ClearedBy); err != nil {
			return nil, fmt.Errorf("postgres: scan hold: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
