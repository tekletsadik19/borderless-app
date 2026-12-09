// Package ledger implements the append-only double-entry ledger — the
// financial system of record. See
// docs/architecture/ARCHITECTURE.md "Ledger" and "Idempotency", and
// migrations/0001_init.up.sql for the schema this package writes to.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// OwnerType is who an Account belongs to.
type OwnerType string

// OwnerType values.
const (
	OwnerTypeUser     OwnerType = "user"
	OwnerTypePartner  OwnerType = "partner"
	OwnerTypeInternal OwnerType = "internal"
)

// AccountType is what an Account is for.
type AccountType string

// AccountType values.
const (
	AccountTypeWallet     AccountType = "wallet"
	AccountTypeSettlement AccountType = "settlement"
	AccountTypeRevenue    AccountType = "revenue"
	AccountTypeSuspense   AccountType = "suspense"
	AccountTypeSavings    AccountType = "savings"
)

// Direction is which side of a double-entry pair an Entry is.
type Direction string

// Direction values.
const (
	Debit  Direction = "debit"
	Credit Direction = "credit"
)

// Account is one ledger account: a user's EUR wallet, a partner's ETB
// settlement account, the platform's fee-revenue account, etc.
type Account struct {
	ID          string
	OwnerType   OwnerType
	OwnerID     string
	Currency    string
	AccountType AccountType
}

// Entry is one leg of a transaction. AmountMinorUnits is always a
// positive magnitude — Direction carries the sign, so there is exactly
// one way to represent a given entry.
type Entry struct {
	ID               string
	TransactionID    string
	AccountID        string
	AmountMinorUnits int64
	Currency         string
	Direction        Direction
	IdempotencyKey   string
	// RequireSufficientFunds (debits only) makes the post fail with
	// ErrInsufficientFunds rather than overdraw the account.
	RequireSufficientFunds bool
}

var (
	// ErrUnbalancedTransaction is returned by Ledger.Post before any
	// database round trip when the given entries do not net to zero
	// per currency — the same invariant the DB's constraint trigger
	// enforces, checked here first so a caller gets an immediate,
	// specific error rather than a raw constraint-violation error from
	// Postgres.
	ErrUnbalancedTransaction = errors.New("ledger: entries do not balance to zero per currency")

	// ErrNoEntries is returned when Post is called with zero entries —
	// there is no such thing as a transaction with no legs.
	ErrNoEntries = errors.New("ledger: transaction must have at least one entry")

	// ErrInsufficientFunds is returned when a debit that asked for
	// RequireSufficientFunds would take its account below zero.
	ErrInsufficientFunds = errors.New("ledger: insufficient funds")

	// ErrInvalidEntry is returned for an entry that is malformed on its
	// own, e.g. RequireSufficientFunds on a credit.
	ErrInvalidEntry = errors.New("ledger: invalid entry")
)

// Repository is the persistence boundary for accounts and entries.
// The Postgres implementation lives in this service's
// internal/postgres package; Ledger depends only on this interface so
// its balance-validation logic is unit-testable without a database.
type Repository interface {
	CreateAccount(ctx context.Context, account Account) error
	// EnsureAccount returns the ID of the account matching
	// (OwnerType, OwnerID, Currency, AccountType), creating it with
	// the given ID if none exists. Safe under concurrent callers.
	EnsureAccount(ctx context.Context, account Account) (id string, err error)
	// PostEntries inserts every entry atomically. An entry whose
	// (idempotency_key, account_id) pair already exists is silently
	// skipped (this is what makes a retried post a no-op, not a
	// duplicate) rather than erroring — callers that need to know
	// whether a specific entry was newly inserted should not rely on
	// this method's return alone to detect that; the ledger's
	// idempotency guarantee only promises "money is never moved
	// twice", not "the caller is told which retry attempt won".
	PostEntries(ctx context.Context, entries []Entry) error
	// ListBalances returns the balance (credits minus debits) of every
	// account the owner has of accountType, one per currency, ordered by
	// currency. It never creates an account.
	ListBalances(ctx context.Context, ownerType OwnerType, ownerID string, accountType AccountType) ([]AccountBalance, error)
}

// AccountBalance is one account's balance in its currency, in minor units.
type AccountBalance struct {
	Currency          string
	BalanceMinorUnits int64
}

// Ledger validates and posts double-entry transactions.
type Ledger struct {
	repo Repository
}

// New returns a Ledger backed by the given Repository.
func New(repo Repository) *Ledger {
	return &Ledger{repo: repo}
}

// EnsureAccount returns the existing account matching the given
// identity, or creates it.
func (l *Ledger) EnsureAccount(ctx context.Context, account Account) (string, error) {
	id, err := l.repo.EnsureAccount(ctx, account)
	if err != nil {
		return "", fmt.Errorf("ledger: ensure account: %w", err)
	}
	return id, nil
}

// Post validates that entries balance to zero per currency, then
// writes them atomically via the repository. Validating here, before
// any database round trip, means a caller's bug (e.g. a fee posted
// without its offsetting revenue entry) fails fast with a clear error
// instead of surfacing as an opaque Postgres constraint violation —
// the database trigger (migrations/0001_init.up.sql) still enforces
// the same invariant as a backstop against a bug in this validation
// itself.
func (l *Ledger) Post(ctx context.Context, entries []Entry) error {
	if len(entries) == 0 {
		return ErrNoEntries
	}

	if err := validateBalanced(entries); err != nil {
		return err
	}

	if err := l.repo.PostEntries(ctx, entries); err != nil {
		return fmt.Errorf("ledger: post entries: %w", err)
	}

	return nil
}

// ListBalances returns the owner's balances for one account type.
func (l *Ledger) ListBalances(ctx context.Context, ownerType OwnerType, ownerID string, accountType AccountType) ([]AccountBalance, error) {
	balances, err := l.repo.ListBalances(ctx, ownerType, ownerID, accountType)
	if err != nil {
		return nil, fmt.Errorf("ledger: list balances: %w", err)
	}
	return balances, nil
}

func validateBalanced(entries []Entry) error {
	netByCurrency := make(map[string]int64)

	for _, e := range entries {
		if e.AmountMinorUnits <= 0 {
			return fmt.Errorf("%w: entry %s has non-positive amount %d", ErrUnbalancedTransaction, e.ID, e.AmountMinorUnits)
		}

		if strings.TrimSpace(e.IdempotencyKey) == "" {
			return fmt.Errorf("%w: entry %s is missing idempotency key", ErrInvalidEntry, e.ID)
		}

		if e.RequireSufficientFunds && e.Direction != Debit {
			return fmt.Errorf("%w: entry %s requires sufficient funds but is not a debit", ErrInvalidEntry, e.ID)
		}

		switch e.Direction {
		case Debit:
			netByCurrency[e.Currency] += e.AmountMinorUnits
		case Credit:
			netByCurrency[e.Currency] -= e.AmountMinorUnits
		default:
			return fmt.Errorf("ledger: entry %s has invalid direction %q", e.ID, e.Direction)
		}
	}

	for currency, net := range netByCurrency {
		if net != 0 {
			return fmt.Errorf("%w: currency %s nets to %d minor units", ErrUnbalancedTransaction, currency, net)
		}
	}

	return nil
}
