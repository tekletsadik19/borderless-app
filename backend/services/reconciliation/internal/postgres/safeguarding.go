package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/borderless/backend/services/reconciliation/internal/safeguarding"
)

// IngestStatement stores a statement and its closing balances once.
// Ingesting identical bytes again returns the first statement's ID with
// duplicate=true.
func (s *Store) IngestStatement(ctx context.Context, raw []byte, contentType string, balances []safeguarding.Balance) (id, digest string, duplicate bool, err error) {
	sum := sha256.Sum256(raw)
	digest = hex.EncodeToString(sum[:])
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", "", false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id = uuid.NewString()
	tag, err := tx.Exec(ctx, `INSERT INTO safeguarding_statements (id, sha256, content_type, raw) VALUES ($1, $2, $3, $4) ON CONFLICT (sha256) DO NOTHING`,
		id, digest, contentType, raw)
	if err != nil {
		return "", "", false, fmt.Errorf("postgres: insert statement: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if err := tx.QueryRow(ctx, `SELECT id::text FROM safeguarding_statements WHERE sha256 = $1`, digest).Scan(&id); err != nil {
			return "", "", false, err
		}
		return id, digest, true, nil
	}
	for _, b := range balances {
		if _, err := tx.Exec(ctx, `INSERT INTO safeguarding_balances (statement_id, account_iban, currency, value_date, closing_minor) VALUES ($1, $2, $3, $4, $5)`,
			id, b.IBAN, b.Currency, b.ValueDate, b.Minor); err != nil {
			return "", "", false, fmt.Errorf("postgres: insert balance: %w", err)
		}
	}
	return id, digest, false, tx.Commit(ctx)
}

// ClosingBalance is the held amount for a value date and currency: per
// safeguarding account, the closing balance from the most recently
// received statement covering that day, summed across accounts.
func (s *Store) ClosingBalance(ctx context.Context, valueDate time.Time, currency string) (held int64, statementID string, found bool, err error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT DISTINCT ON (b.account_iban) b.closing_minor, b.statement_id::text
		FROM safeguarding_balances b JOIN safeguarding_statements s ON s.id = b.statement_id
		WHERE b.value_date = $1 AND b.currency = $2
		ORDER BY b.account_iban, s.seq DESC`, valueDate, currency)
	if err != nil {
		return 0, "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var minor int64
		if err := rows.Scan(&minor, &statementID); err != nil {
			return 0, "", false, err
		}
		held += minor
		found = true
	}
	return held, statementID, found, rows.Err()
}

var _ safeguarding.Store = (*Store)(nil)

// SaveResult implements safeguarding.Store.
func (s *Store) SaveResult(ctx context.Context, r safeguarding.Result) (safeguarding.Result, error) {
	r.ID = uuid.NewString()
	var stmt *string
	if r.StatementID != "" {
		stmt = &r.StatementID
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO safeguarding_checks (id, value_date, currency, outcome, required_minor, held_minor, statement_id, checked_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		r.ID, r.ValueDate, r.Currency, string(r.Outcome), r.Required, r.Held, stmt, r.CheckedAt)
	if err != nil {
		return safeguarding.Result{}, fmt.Errorf("postgres: insert safeguarding check: %w", err)
	}
	return r, nil
}

// LatestOutcome implements safeguarding.Store.
func (s *Store) LatestOutcome(ctx context.Context, valueDate time.Time, currency string) (safeguarding.Outcome, bool, error) {
	var outcome string
	err := s.Pool.QueryRow(ctx, `SELECT outcome FROM safeguarding_checks WHERE value_date = $1 AND currency = $2 ORDER BY seq DESC LIMIT 1`,
		valueDate, currency).Scan(&outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return safeguarding.Outcome(outcome), err == nil, err
}

// WithLock runs fn only if no other replica holds the named advisory lock,
// and reports whether it ran.
func (s *Store) WithLock(ctx context.Context, name string, fn func(context.Context) error) (bool, error) {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext($1))`, name).Scan(&got); err != nil || !got {
		return false, err
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext($1))`, name) }()
	return true, fn(ctx)
}
