package postgres

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// EntryRecord is a posted entry as reconciliation reads it.
type EntryRecord struct {
	ID             string
	TransactionID  string
	IdempotencyKey string
	Direction      string
	Amount         int64
	Currency       string
	CreatedAt      time.Time
}

// EntryFilter selects one account's entries in [From, To).
type EntryFilter struct {
	OwnerType, OwnerID, Currency, AccountType string
	From, To                                  time.Time
	PageToken                                 string
	PageSize                                  int
}

// ListEntries returns one page of an account's entries, oldest first, and
// the token for the next page ("" at the end). The cursor is the last
// row's (created_at, id), so pages stay stable while entries are added.
func (r *Repository) ListEntries(ctx context.Context, f EntryFilter) ([]EntryRecord, string, error) {
	size := f.PageSize
	if size <= 0 || size > 1000 {
		size = 1000
	}
	afterAt, afterID := time.Time{}, ""
	if f.PageToken != "" {
		at, id, err := decodeCursor(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		afterAt, afterID = at, id
	}
	rows, err := r.pool.Query(ctx, `
		SELECT e.id::text, e.transaction_id::text, e.idempotency_key, e.direction, e.amount_minor_units, e.currency, e.created_at
		FROM ledger_entries e
		JOIN accounts a ON a.id = e.account_id
		WHERE a.owner_type = $1 AND a.owner_id = $2 AND a.currency = $3 AND a.account_type = $4
		  AND e.created_at >= $5 AND e.created_at < $6
		  AND ($7::text = '' OR (e.created_at, e.id) > ($8, $7::uuid))
		ORDER BY e.created_at, e.id
		LIMIT $9`,
		f.OwnerType, f.OwnerID, f.Currency, f.AccountType, f.From, f.To, afterID, afterAt, size+1)
	if err != nil {
		return nil, "", fmt.Errorf("postgres: list entries: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (EntryRecord, error) {
		var e EntryRecord
		return e, row.Scan(&e.ID, &e.TransactionID, &e.IdempotencyKey, &e.Direction, &e.Amount, &e.Currency, &e.CreatedAt)
	})
	if err != nil {
		return nil, "", fmt.Errorf("postgres: list entries: %w", err)
	}
	next := ""
	if len(out) > size {
		out = out[:size]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return out, next, nil
}

func encodeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeCursor(token string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("postgres: bad page token")
	}
	at, id, ok := strings.Cut(string(raw), "|")
	t, perr := time.Parse(time.RFC3339Nano, at)
	if !ok || perr != nil || len(id) != 36 {
		return time.Time{}, "", fmt.Errorf("postgres: bad page token")
	}
	return t, id, nil
}

// BalanceTotal is the summed balance of one owner type's accounts of one
// type in one currency.
type BalanceTotal struct {
	Currency     string
	AccountType  string
	Balance      int64 // credits minus debits
	AccountCount int64
}

// SumBalances totals every account of ownerType (only accountTypes, or all
// when empty) per currency and account type, counting entries created
// before asOf. Accounts with no entries yet count as zero.
func (r *Repository) SumBalances(ctx context.Context, ownerType string, accountTypes []string, asOf time.Time) ([]BalanceTotal, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT a.currency, a.account_type,
		       COALESCE(SUM(CASE e.direction WHEN 'credit' THEN e.amount_minor_units ELSE -e.amount_minor_units END), 0),
		       count(DISTINCT a.id)
		FROM accounts a
		LEFT JOIN ledger_entries e ON e.account_id = a.id AND e.created_at < $3
		WHERE a.owner_type = $1 AND (cardinality($2::text[]) = 0 OR a.account_type = ANY($2))
		GROUP BY a.currency, a.account_type
		ORDER BY a.currency, a.account_type`, ownerType, accountTypes, asOf)
	if err != nil {
		return nil, fmt.Errorf("postgres: sum balances: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BalanceTotal, error) {
		var b BalanceTotal
		return b, row.Scan(&b.Currency, &b.AccountType, &b.Balance, &b.AccountCount)
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: sum balances: %w", err)
	}
	return out, nil
}
