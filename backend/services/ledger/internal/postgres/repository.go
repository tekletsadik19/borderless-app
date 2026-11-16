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

// EnsureAccount implements ledger.Repository. It inserts the account if
// that (owner, currency, type) has none, then reads back whichever row
// holds it — insert and select only, so the account is never updated.
func (r *Repository) EnsureAccount(ctx context.Context, account ledger.Account) (string, error) {
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO accounts (id, owner_type, owner_id, currency, account_type)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (owner_type, owner_id, currency, account_type) WHERE owner_id IS NOT NULL
		DO NOTHING
	`, account.ID, account.OwnerType, account.OwnerID, account.Currency, account.AccountType); err != nil {
		return "", fmt.Errorf("postgres: ensure account: %w", err)
	}
	var id string
	if err := r.pool.QueryRow(ctx, `
		SELECT id FROM accounts
		WHERE owner_type = $1 AND owner_id = $2 AND currency = $3 AND account_type = $4
	`, account.OwnerType, account.OwnerID, account.Currency, account.AccountType).Scan(&id); err != nil {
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

	if err := checkFunds(ctx, tx, entries); err != nil {
		return err
	}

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

// checkFunds enforces Entry.RequireSufficientFunds inside the posting's
// own transaction. It locks each guarded account row first, so two
// concurrent debits against one account serialize and the second sees
// the first's effect. An entry that is already posted (a retry) is
// skipped: it has already been subtracted from the balance, and
// re-checking it would wrongly reject a successful post.
func checkFunds(ctx context.Context, tx pgx.Tx, entries []ledger.Entry) error {
	pending := map[string]int64{} // account -> debits in this posting not yet in the balance
	locked := map[string]bool{}

	for _, e := range entries {
		if !e.RequireSufficientFunds {
			continue
		}
		if !locked[e.AccountID] {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id = $1 FOR UPDATE`, e.AccountID); err != nil {
				return fmt.Errorf("postgres: lock account: %w", err)
			}
			locked[e.AccountID] = true
		}

		var posted bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM ledger_entries WHERE idempotency_key = $1 AND account_id = $2)`,
			e.IdempotencyKey, e.AccountID).Scan(&posted); err != nil {
			return fmt.Errorf("postgres: look up entry: %w", err)
		}
		if posted {
			continue
		}

		var balance int64
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE direction WHEN 'credit' THEN amount_minor_units ELSE -amount_minor_units END), 0)
			FROM ledger_entries WHERE account_id = $1`, e.AccountID).Scan(&balance); err != nil {
			return fmt.Errorf("postgres: account balance: %w", err)
		}
		pending[e.AccountID] += e.AmountMinorUnits
		if balance < pending[e.AccountID] {
			return ledger.ErrInsufficientFunds
		}
	}
	return nil
}

// ListBalances implements ledger.Repository. A LEFT JOIN keeps an account
// with no entries yet (balance 0) in the result.
func (r *Repository) ListBalances(ctx context.Context, ownerType ledger.OwnerType, ownerID string, accountType ledger.AccountType) ([]ledger.AccountBalance, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT a.currency,
		       COALESCE(SUM(CASE e.direction WHEN 'credit' THEN e.amount_minor_units ELSE -e.amount_minor_units END), 0)
		FROM accounts a
		LEFT JOIN ledger_entries e ON e.account_id = a.id
		WHERE a.owner_type = $1 AND a.owner_id = $2 AND a.account_type = $3
		GROUP BY a.currency
		ORDER BY a.currency`, ownerType, ownerID, accountType)
	if err != nil {
		return nil, fmt.Errorf("postgres: list balances: %w", err)
	}
	defer rows.Close()

	var out []ledger.AccountBalance
	for rows.Next() {
		var b ledger.AccountBalance
		if err := rows.Scan(&b.Currency, &b.BalanceMinorUnits); err != nil {
			return nil, fmt.Errorf("postgres: scan balance: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: list balances: %w", err)
	}
	return out, nil
}
