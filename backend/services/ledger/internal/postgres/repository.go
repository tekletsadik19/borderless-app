package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/services/ledger/internal/ledger"
)

// Repository is the Postgres-backed implementation of ledger.Repository.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a Repository backed by the given pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

var _ ledger.Repository = (*Repository)(nil)

// CreateAccount inserts a new account.
func (r *Repository) CreateAccount(ctx context.Context, account ledger.Account) error {
	const q = `
		INSERT INTO accounts (id, owner_type, owner_id, currency, account_type)
		VALUES ($1, $2, $3, $4, $5)
	`

	var ownerID any
	if account.OwnerID != "" {
		ownerID = account.OwnerID
	}

	_, err := r.pool.Exec(ctx, q, account.ID, account.OwnerType, ownerID, account.Currency, account.AccountType)
	if err != nil {
		return fmt.Errorf("postgres: create account: %w", err)
	}
	return nil
}

// EnsureAccount implements ledger.Repository. The no-op DO UPDATE
// (rather than DO NOTHING) is what lets RETURNING yield the existing
// row's ID on conflict.
func (r *Repository) EnsureAccount(ctx context.Context, account ledger.Account) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO accounts (id, owner_type, owner_id, currency, account_type)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (owner_type, owner_id, currency, account_type) WHERE owner_id IS NOT NULL
		DO UPDATE SET owner_type = EXCLUDED.owner_type
		RETURNING id
	`, account.ID, account.OwnerType, account.OwnerID, account.Currency, account.AccountType).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("postgres: ensure account: %w", err)
	}
	return id, nil
}

// PostEntries inserts every entry inside a single database transaction,
// so either all legs of a ledger.Entry batch land or none do. Each
// insert uses ON CONFLICT (idempotency_key, account_id) DO NOTHING,
// which is what makes retrying an already-applied post a no-op rather
// than a duplicate-key error or a second entry. The deferred
// ledger_entries_balanced constraint trigger (see
// migrations/0001_init.up.sql) is the database-level backstop for the
// same balance invariant ledger.Ledger.Post already validated before
// calling this method.
func (r *Repository) PostEntries(ctx context.Context, entries []ledger.Entry) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const q = `
		INSERT INTO ledger_entries
			(id, transaction_id, account_id, amount_minor_units, currency, direction, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (idempotency_key, account_id) DO NOTHING
	`

	batch := &pgx.Batch{}
	for _, e := range entries {
		batch.Queue(q, e.ID, e.TransactionID, e.AccountID, e.AmountMinorUnits, e.Currency, e.Direction, e.IdempotencyKey)
	}

	results := tx.SendBatch(ctx, batch)
	for range entries {
		if _, err := results.Exec(); err != nil {
			_ = results.Close()
			return fmt.Errorf("postgres: insert ledger entry: %w", err)
		}
	}
	if err := results.Close(); err != nil {
		return fmt.Errorf("postgres: close batch: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit: %w", err)
	}

	return nil
}
