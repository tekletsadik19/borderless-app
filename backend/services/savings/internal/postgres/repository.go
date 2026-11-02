package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/savings/internal/savings"
)

// Repository is the Postgres-backed savings.Repository.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a Repository backed by the given pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

var _ savings.Repository = (*Repository)(nil)

const accountCols = `id, user_id, currency, balance_minor_units, yield_enabled`

func scanAccount(row pgx.Row) (savings.Account, error) {
	var a savings.Account
	err := row.Scan(&a.ID, &a.UserID, &a.Currency, &a.Balance, &a.YieldEnabled)
	return a, err
}

// EnsureAccount implements savings.Repository. The no-op DO UPDATE is
// what lets RETURNING yield the existing row on conflict.
func (r *Repository) EnsureAccount(ctx context.Context, userID, currency string) (savings.Account, error) {
	a, err := scanAccount(r.pool.QueryRow(ctx, `
		INSERT INTO savings_accounts (id, user_id, currency) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, currency) DO UPDATE SET user_id = EXCLUDED.user_id
		RETURNING `+accountCols, uuid.NewString(), userID, currency))
	if err != nil {
		return savings.Account{}, fmt.Errorf("postgres: ensure account: %w", err)
	}
	return a, nil
}

// FindAccount implements savings.Repository.
func (r *Repository) FindAccount(ctx context.Context, userID, currency string) (savings.Account, bool, error) {
	a, err := scanAccount(r.pool.QueryRow(ctx,
		`SELECT `+accountCols+` FROM savings_accounts WHERE user_id = $1 AND currency = $2`, userID, currency))
	if errors.Is(err, pgx.ErrNoRows) {
		return savings.Account{}, false, nil
	}
	if err != nil {
		return savings.Account{}, false, fmt.Errorf("postgres: find account: %w", err)
	}
	return a, true, nil
}

const moveCols = `id, account_id, idempotency_key, kind, amount_minor_units, currency, status, failure_reason`

func scanMove(row pgx.Row) (savings.Move, error) {
	var m savings.Move
	var kind, status string
	err := row.Scan(&m.ID, &m.AccountID, &m.IdempotencyKey, &kind, &m.Amount.AmountMinorUnits, &m.Amount.Currency, &status, &m.FailureReason)
	m.Kind, m.Status = savings.MoveKind(kind), savings.MoveStatus(status)
	return m, err
}

// BeginMove implements savings.Repository. The account row is locked
// for the whole transaction, so two concurrent withdrawals serialize
// and the second sees the first one's reservation.
func (r *Repository) BeginMove(ctx context.Context, m savings.Move) (savings.Move, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return savings.Move{}, false, fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var balance int64
	if err := tx.QueryRow(ctx, `SELECT balance_minor_units FROM savings_accounts WHERE id = $1 FOR UPDATE`, m.AccountID).Scan(&balance); err != nil {
		return savings.Move{}, false, fmt.Errorf("postgres: lock account: %w", err)
	}

	existing, err := scanMove(tx.QueryRow(ctx,
		`SELECT `+moveCols+` FROM savings_moves WHERE account_id = $1 AND idempotency_key = $2`, m.AccountID, m.IdempotencyKey))
	switch {
	case err == nil:
		if existing.Kind != m.Kind || existing.Amount != m.Amount {
			return savings.Move{}, false, savings.ErrKeyReusedWithChanges
		}
		return existing, false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return savings.Move{}, false, fmt.Errorf("postgres: look up move: %w", err)
	}

	if m.Kind == savings.MoveWithdraw {
		if balance < m.Amount.AmountMinorUnits {
			return savings.Move{}, false, savings.ErrInsufficientFunds
		}
		if _, err := tx.Exec(ctx,
			`UPDATE savings_accounts SET balance_minor_units = balance_minor_units - $2, updated_at = now() WHERE id = $1`,
			m.AccountID, m.Amount.AmountMinorUnits); err != nil {
			return savings.Move{}, false, fmt.Errorf("postgres: reserve: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO savings_moves (id, account_id, idempotency_key, kind, amount_minor_units, currency, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending')`,
		m.ID, m.AccountID, m.IdempotencyKey, string(m.Kind), m.Amount.AmountMinorUnits, m.Amount.Currency); err != nil {
		return savings.Move{}, false, fmt.Errorf("postgres: insert move: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return savings.Move{}, false, fmt.Errorf("postgres: commit: %w", err)
	}
	m.Status = savings.MovePending
	return m, true, nil
}

// FinishMove implements savings.Repository.
func (r *Repository) FinishMove(ctx context.Context, moveID string, settled bool, reason string) (savings.Account, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return savings.Account{}, fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	m, err := scanMove(tx.QueryRow(ctx, `SELECT `+moveCols+` FROM savings_moves WHERE id = $1 FOR UPDATE`, moveID))
	if err != nil {
		return savings.Account{}, fmt.Errorf("postgres: load move: %w", err)
	}

	if m.Status == savings.MovePending {
		var delta int64
		switch {
		case settled && m.Kind == savings.MoveDeposit:
			delta = m.Amount.AmountMinorUnits
		case !settled && m.Kind == savings.MoveWithdraw:
			delta = m.Amount.AmountMinorUnits // release the reservation
		}
		if delta != 0 {
			if _, err := tx.Exec(ctx,
				`UPDATE savings_accounts SET balance_minor_units = balance_minor_units + $2, updated_at = now() WHERE id = $1`,
				m.AccountID, delta); err != nil {
				return savings.Account{}, fmt.Errorf("postgres: apply balance: %w", err)
			}
		}
		status := savings.MoveFailed
		if settled {
			status, reason = savings.MoveSettled, ""
		}
		if _, err := tx.Exec(ctx,
			`UPDATE savings_moves SET status = $2, failure_reason = $3, updated_at = now() WHERE id = $1`,
			moveID, string(status), reason); err != nil {
			return savings.Account{}, fmt.Errorf("postgres: finish move: %w", err)
		}
	}

	a, err := scanAccount(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM savings_accounts WHERE id = $1`, m.AccountID))
	if err != nil {
		return savings.Account{}, fmt.Errorf("postgres: reload account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return savings.Account{}, fmt.Errorf("postgres: commit: %w", err)
	}
	return a, nil
}

// SetYieldEnabled implements savings.Repository.
func (r *Repository) SetYieldEnabled(ctx context.Context, accountID string, enabled bool) error {
	if _, err := r.pool.Exec(ctx,
		`UPDATE savings_accounts SET yield_enabled = $2, updated_at = now() WHERE id = $1`, accountID, enabled); err != nil {
		return fmt.Errorf("postgres: set yield enabled: %w", err)
	}
	return nil
}

// ApplyCredit implements savings.Repository. The unique
// (account_id, credit_date) constraint is the double-credit guard.
func (r *Repository) ApplyCredit(ctx context.Context, accountID, date string, amount int64, rateBps int32) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO yield_credits (id, account_id, credit_date, amount_minor_units, annual_basis_points)
		VALUES ($1, $2, $3::date, $4, $5)
		ON CONFLICT (account_id, credit_date) DO NOTHING`,
		uuid.NewString(), accountID, date, amount, rateBps)
	if err != nil {
		return false, fmt.Errorf("postgres: insert credit: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE savings_accounts SET balance_minor_units = balance_minor_units + $2, updated_at = now() WHERE id = $1`,
		accountID, amount); err != nil {
		return false, fmt.Errorf("postgres: credit balance: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("postgres: commit: %w", err)
	}
	return true, nil
}

// RecentCredits implements savings.Repository.
func (r *Repository) RecentCredits(ctx context.Context, accountID string, limit int) ([]savings.Credit, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT to_char(credit_date, 'YYYY-MM-DD'), amount_minor_units FROM yield_credits
		WHERE account_id = $1 ORDER BY credit_date DESC LIMIT $2`, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: recent credits: %w", err)
	}
	defer rows.Close()
	var out []savings.Credit
	for rows.Next() {
		var c savings.Credit
		if err := rows.Scan(&c.Date, &c.Amount); err != nil {
			return nil, fmt.Errorf("postgres: scan credit: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EarnedSince implements savings.Repository.
func (r *Repository) EarnedSince(ctx context.Context, accountID, fromDate string) (int64, error) {
	var sum int64
	if err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount_minor_units), 0) FROM yield_credits
		WHERE account_id = $1 AND credit_date >= $2::date`, accountID, fromDate).Scan(&sum); err != nil {
		return 0, fmt.Errorf("postgres: earned since: %w", err)
	}
	return sum, nil
}

// AccrualCandidates implements savings.Repository.
func (r *Repository) AccrualCandidates(ctx context.Context, currency string) ([]savings.Account, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+accountCols+` FROM savings_accounts
		WHERE currency = $1 AND balance_minor_units > 0 AND yield_enabled ORDER BY id`, currency)
	if err != nil {
		return nil, fmt.Errorf("postgres: accrual candidates: %w", err)
	}
	defer rows.Close()
	var out []savings.Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan account: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PendingMoves implements savings.Repository.
func (r *Repository) PendingMoves(ctx context.Context, olderThan time.Time, limit int) ([]savings.PendingMove, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.id, m.account_id, m.idempotency_key, m.kind, m.amount_minor_units, m.currency, m.status, m.failure_reason, a.user_id
		FROM savings_moves m JOIN savings_accounts a ON a.id = m.account_id
		WHERE m.status = 'pending' AND m.created_at < $1
		ORDER BY m.created_at LIMIT $2`, olderThan, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: pending moves: %w", err)
	}
	defer rows.Close()
	var out []savings.PendingMove
	for rows.Next() {
		var p savings.PendingMove
		var kind, status string
		if err := rows.Scan(&p.ID, &p.AccountID, &p.IdempotencyKey, &kind, &p.Amount.AmountMinorUnits, &p.Amount.Currency, &status, &p.FailureReason, &p.UserID); err != nil {
			return nil, fmt.Errorf("postgres: scan pending move: %w", err)
		}
		p.Kind, p.Status = savings.MoveKind(kind), savings.MoveStatus(status)
		out = append(out, p)
	}
	return out, rows.Err()
}

// TotalBalance implements savings.Repository.
func (r *Repository) TotalBalance(ctx context.Context, currency string) (int64, error) {
	var sum int64
	if err := r.pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(balance_minor_units), 0)::bigint FROM savings_accounts WHERE currency = $1`, currency).Scan(&sum); err != nil {
		return 0, fmt.Errorf("postgres: total balance: %w", err)
	}
	return sum, nil
}
