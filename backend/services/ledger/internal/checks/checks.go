// Package checks keeps proving the ledger is right, rather than trusting
// that the write path's guards always held. It runs on a timer inside the
// ledger service and:
//
//   - verifies every transaction balances per currency (the deferred
//     trigger should make this impossible; this catches the trigger being
//     dropped or bypassed);
//   - verifies no customer-owned account (wallet, savings, in-flight) is
//     negative — the customer can never owe us through the ledger;
//   - finds stale holds: money in a sender's in-flight account with no
//     movement for longer than a transfer can live, i.e. a transfer that
//     neither settled nor gave the money back;
//   - verifies total debits equal total credits per currency;
//   - writes a daily trial balance (write-once) for finance and reporting.
//
// Every violation is logged at error level with a stable message, which is
// what alerting matches on until metrics land (#52).
package checks

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ViolationMessage is the log message every violation is reported with.
const ViolationMessage = "ledger invariant violated"

// DefaultStaleHoldAfter is how long money may sit in an in-flight account
// with no movement before it is reported: the transfer workflow's 24h
// execution timeout plus an hour of slack.
const DefaultStaleHoldAfter = 25 * time.Hour

// Unbalanced is a transaction whose entries do not net to zero.
type Unbalanced struct {
	TransactionID string
	Currency      string
	NetMinorUnits int64
}

// AccountIssue is an account whose balance breaks a rule.
type AccountIssue struct {
	AccountID         string
	OwnerID           string
	AccountType       string
	Currency          string
	BalanceMinorUnits int64
	LastMovement      time.Time
}

// CurrencyImbalance is a currency whose total debits and credits differ.
type CurrencyImbalance struct {
	Currency      string
	NetMinorUnits int64
}

// Report is the outcome of one run of the checks.
type Report struct {
	CheckedAt         time.Time
	Unbalanced        []Unbalanced
	NegativeCustomers []AccountIssue
	StaleHolds        []AccountIssue
	CurrencyImbalance []CurrencyImbalance
}

// OK reports whether nothing was found.
func (r Report) OK() bool {
	return len(r.Unbalanced) == 0 && len(r.NegativeCustomers) == 0 && len(r.StaleHolds) == 0 && len(r.CurrencyImbalance) == 0
}

// Run executes every check once against db, as of now.
func Run(ctx context.Context, db *pgxpool.Pool, now time.Time, staleAfter time.Duration) (Report, error) {
	rep := Report{CheckedAt: now.UTC()}
	var err error

	if rep.Unbalanced, err = collect(ctx, db, `
		SELECT transaction_id::text, currency,
		       SUM(CASE direction WHEN 'debit' THEN amount_minor_units ELSE -amount_minor_units END)
		FROM ledger_entries
		GROUP BY transaction_id, currency
		HAVING SUM(CASE direction WHEN 'debit' THEN amount_minor_units ELSE -amount_minor_units END) <> 0
		ORDER BY transaction_id, currency`, nil,
		func(row pgx.CollectableRow) (Unbalanced, error) {
			var u Unbalanced
			return u, row.Scan(&u.TransactionID, &u.Currency, &u.NetMinorUnits)
		}); err != nil {
		return rep, fmt.Errorf("checks: unbalanced transactions: %w", err)
	}

	if rep.NegativeCustomers, err = collect(ctx, db, balancesSQL(`a.owner_type = 'user'`, `HAVING `+balanceExpr+` < 0`), nil, scanIssue); err != nil {
		return rep, fmt.Errorf("checks: negative customer balances: %w", err)
	}

	if rep.StaleHolds, err = collect(ctx, db, balancesSQL(`a.owner_type = 'user' AND a.account_type = 'suspense'`,
		`HAVING `+balanceExpr+` <> 0 AND max(e.created_at) < $1`), []any{now.Add(-staleAfter)}, scanIssue); err != nil {
		return rep, fmt.Errorf("checks: stale holds: %w", err)
	}

	if rep.CurrencyImbalance, err = collect(ctx, db, `
		SELECT currency, SUM(CASE direction WHEN 'debit' THEN amount_minor_units ELSE -amount_minor_units END)
		FROM ledger_entries
		GROUP BY currency
		HAVING SUM(CASE direction WHEN 'debit' THEN amount_minor_units ELSE -amount_minor_units END) <> 0
		ORDER BY currency`, nil,
		func(row pgx.CollectableRow) (CurrencyImbalance, error) {
			var c CurrencyImbalance
			return c, row.Scan(&c.Currency, &c.NetMinorUnits)
		}); err != nil {
		return rep, fmt.Errorf("checks: currency totals: %w", err)
	}
	return rep, nil
}

// balanceExpr is an account's balance: credits minus debits.
const balanceExpr = `SUM(CASE e.direction WHEN 'credit' THEN e.amount_minor_units ELSE -e.amount_minor_units END)`

func balancesSQL(where, having string) string {
	return `
		SELECT a.id::text, COALESCE(a.owner_id::text, ''), a.account_type, a.currency, ` + balanceExpr + `, max(e.created_at)
		FROM accounts a
		JOIN ledger_entries e ON e.account_id = a.id
		WHERE ` + where + `
		GROUP BY a.id
		` + having + `
		ORDER BY a.id`
}

func scanIssue(row pgx.CollectableRow) (AccountIssue, error) {
	var i AccountIssue
	return i, row.Scan(&i.AccountID, &i.OwnerID, &i.AccountType, &i.Currency, &i.BalanceMinorUnits, &i.LastMovement)
}

func collect[T any](ctx context.Context, db *pgxpool.Pool, sql string, args []any, scan pgx.RowToFunc[T]) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// TrialBalanceRow is one line of a day's trial balance.
type TrialBalanceRow struct {
	AsOf              time.Time
	Currency          string
	OwnerType         string
	AccountType       string
	DebitsMinorUnits  int64
	CreditsMinorUnits int64
	EntryCount        int64
}

// SnapshotTrialBalance writes the trial balance for the UTC day asOf (all
// entries created before the following midnight), once: if that day was
// already written, nothing changes. It reports whether it wrote the day.
func SnapshotTrialBalance(ctx context.Context, db *pgxpool.Pool, asOf time.Time) (bool, error) {
	day := time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	tag, err := db.Exec(ctx, `
		INSERT INTO trial_balances (as_of, currency, owner_type, account_type, debits_minor_units, credits_minor_units, entry_count)
		SELECT $1::date, e.currency, a.owner_type, a.account_type,
		       COALESCE(SUM(e.amount_minor_units) FILTER (WHERE e.direction = 'debit'), 0),
		       COALESCE(SUM(e.amount_minor_units) FILTER (WHERE e.direction = 'credit'), 0),
		       count(*)
		FROM ledger_entries e
		JOIN accounts a ON a.id = e.account_id
		WHERE e.created_at < $2
		  AND NOT EXISTS (SELECT 1 FROM trial_balances t WHERE t.as_of = $1::date)
		GROUP BY e.currency, a.owner_type, a.account_type
		ON CONFLICT DO NOTHING`, day, day.Add(24*time.Hour))
	if err != nil {
		return false, fmt.Errorf("checks: trial balance for %s: %w", day.Format(time.DateOnly), err)
	}
	return tag.RowsAffected() > 0, nil
}

// TrialBalance reads a written day back.
func TrialBalance(ctx context.Context, db *pgxpool.Pool, asOf time.Time) ([]TrialBalanceRow, error) {
	return collect(ctx, db, `
		SELECT as_of, currency, owner_type, account_type, debits_minor_units, credits_minor_units, entry_count
		FROM trial_balances WHERE as_of = $1::date
		ORDER BY currency, owner_type, account_type`, []any{asOf.UTC()},
		func(row pgx.CollectableRow) (TrialBalanceRow, error) {
			var r TrialBalanceRow
			return r, row.Scan(&r.AsOf, &r.Currency, &r.OwnerType, &r.AccountType, &r.DebitsMinorUnits, &r.CreditsMinorUnits, &r.EntryCount)
		})
}

// Checker runs the checks on a timer. Every replica runs one; a
// transaction-scoped advisory lock lets only one of them work per tick.
type Checker struct {
	Pool       *pgxpool.Pool
	Logger     *slog.Logger
	Interval   time.Duration // default 15m
	StaleAfter time.Duration // default DefaultStaleHoldAfter
	Now        func() time.Time
}

// Run checks immediately and then every Interval until ctx is cancelled.
func (c *Checker) Run(ctx context.Context) {
	interval := c.Interval
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := c.Tick(ctx); err != nil && ctx.Err() == nil {
			c.Logger.Error("ledger checks failed to run", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick runs the checks and yesterday's trial balance once, unless another
// replica is doing it right now. It logs every violation and returns the
// report (zero if skipped).
func (c *Checker) Tick(ctx context.Context) (Report, error) {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	stale := c.StaleAfter
	if stale <= 0 {
		stale = DefaultStaleHoldAfter
	}

	conn, err := c.Pool.Acquire(ctx)
	if err != nil {
		return Report{}, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('ledger:checks'))`).Scan(&got); err != nil {
		return Report{}, err
	}
	if !got {
		return Report{}, nil
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('ledger:checks'))`)
	}()

	at := now().UTC()
	rep, err := Run(ctx, c.Pool, at, stale)
	if err != nil {
		return rep, err
	}
	c.report(rep)

	yesterday := at.AddDate(0, 0, -1)
	if wrote, err := SnapshotTrialBalance(ctx, c.Pool, yesterday); err != nil {
		return rep, err
	} else if wrote {
		c.Logger.Info("trial balance written", "as_of", yesterday.Format(time.DateOnly))
	}
	return rep, nil
}

func (c *Checker) report(r Report) {
	for _, u := range r.Unbalanced {
		c.Logger.Error(ViolationMessage, "check", "unbalanced_transaction", "transaction_id", u.TransactionID, "currency", u.Currency, "net_minor_units", u.NetMinorUnits)
	}
	for _, a := range r.NegativeCustomers {
		c.Logger.Error(ViolationMessage, "check", "negative_customer_balance", "account_id", a.AccountID, "account_type", a.AccountType, "currency", a.Currency, "balance_minor_units", a.BalanceMinorUnits)
	}
	for _, a := range r.StaleHolds {
		c.Logger.Error(ViolationMessage, "check", "stale_hold", "account_id", a.AccountID, "currency", a.Currency, "balance_minor_units", a.BalanceMinorUnits, "last_movement", a.LastMovement)
	}
	for _, x := range r.CurrencyImbalance {
		c.Logger.Error(ViolationMessage, "check", "currency_imbalance", "currency", x.Currency, "net_minor_units", x.NetMinorUnits)
	}
	if r.OK() {
		c.Logger.Info("ledger checks passed", "checked_at", r.CheckedAt)
	}
}
