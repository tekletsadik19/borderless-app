package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/wallet/internal/wallet"
)

// Repository is the Postgres-backed wallet.Store.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository returns a Repository backed by pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

var _ wallet.Store = (*Repository)(nil)

const columns = `user_id, reference, kind, method, currency, minor_units, counter_currency, counter_minor_units, created_at`

func scan(row pgx.Row) (wallet.Entry, error) {
	var e wallet.Entry
	var kind, method string
	err := row.Scan(&e.UserID, &e.Reference, &kind, &method, &e.Money.Currency, &e.Money.AmountMinorUnits,
		&e.Counter.Currency, &e.Counter.AmountMinorUnits, &e.CreatedAt)
	e.Kind, e.Method = wallet.Kind(kind), wallet.Method(method)
	return e, err
}

// Find implements wallet.Store.
func (r *Repository) Find(ctx context.Context, userID, reference string) (wallet.Entry, bool, error) {
	e, err := scan(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM wallet_entries WHERE user_id = $1 AND reference = $2`, userID, reference))
	if errors.Is(err, pgx.ErrNoRows) {
		return wallet.Entry{}, false, nil
	}
	if err != nil {
		return wallet.Entry{}, false, fmt.Errorf("postgres: find wallet entry: %w", err)
	}
	return e, true, nil
}

// Insert implements wallet.Store. A row already there (a retry) is left alone.
func (r *Repository) Insert(ctx context.Context, e wallet.Entry) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO wallet_entries (user_id, reference, kind, method, currency, minor_units, counter_currency, counter_minor_units, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (user_id, reference) DO NOTHING`,
		e.UserID, e.Reference, string(e.Kind), string(e.Method), e.Money.Currency, e.Money.AmountMinorUnits,
		e.Counter.Currency, e.Counter.AmountMinorUnits, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("postgres: insert wallet entry: %w", err)
	}
	return nil
}

// List implements wallet.Store: everything the app shows, newest first.
func (r *Repository) List(ctx context.Context, userID string, limit int) ([]wallet.Entry, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+columns+` FROM wallet_entries
		WHERE user_id = $1 AND kind <> 'debit'
		ORDER BY created_at DESC, reference DESC
		LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list wallet entries: %w", err)
	}
	defer rows.Close()
	var out []wallet.Entry
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan wallet entry: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
