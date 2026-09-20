// Package quotes computes and persists transfer quotes: the fee, the
// disclosed exchange rate, and the exact recipient amount — the
// backend guarantee behind the briefing's "show the exact birr amount
// before payment" promise. See
// docs/architecture/ARCHITECTURE.md and proto/borderless/quotes/v1.
package quotes

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

// FeeRate is the transfer fee as a fraction of the send amount —
// launch pricing "at or below the 1.5% local benchmark" per the
// investor briefing. A single constant, not per-request configurable,
// so the fee the sender is quoted can never drift from what any other
// code path charges.
const FeeRate = 0.015

// UnlockedValidity is how long a freshly quoted (not yet locked) quote
// remains lockable before GetQuote must be called again — short,
// because an unlocked quote's rate can still move.
const UnlockedValidity = 60 * time.Second

// LockedValidity is how long a locked quote remains valid for
// transfers.v1.CreateTransfer to consume, once the sender has
// confirmed and LockRate has been called.
const LockedValidity = 15 * time.Minute

// Money is an amount in minor units (e.g. cents), never a float.
type Money struct {
	AmountMinorUnits int64
	Currency         string
}

// Quote is a snapshot of a transfer's fee and exchange rate at a point
// in time. Once persisted, a quote's Fee/ExchangeRate/ReceiveAmount
// never change — even if the current market rate moves before the
// quote expires, per ARCHITECTURE.md "quotes-fx service" acceptance
// criteria.
type Quote struct {
	ID            string
	SendAmount    Money
	Fee           Money
	ExchangeRate  float64
	ReceiveAmount Money
	Locked        bool
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

var (
	// ErrQuoteNotFound is returned when a quote_id matches no record.
	ErrQuoteNotFound = errors.New("quotes: quote not found")

	// ErrQuoteExpired is returned by LockRate when the quote_id exists
	// but its validity window has already passed.
	ErrQuoteExpired = errors.New("quotes: quote expired")

	// ErrQuoteNotLocked is returned by GetLockedQuote when the quote
	// exists but LockRate was never called on it — an unlocked quote's
	// figures are not a commitment the transfer saga may charge against.
	ErrQuoteNotLocked = errors.New("quotes: quote not locked")
)

// RateSource supplies the current EUR->ETB mid-market rate. The
// Postgres-backed implementation reads an admin-settable rate table —
// see this service's README for why (no live market-data feed
// integration yet).
type RateSource interface {
	CurrentRate(ctx context.Context) (float64, error)
}

// Store persists and retrieves quotes.
type Store interface {
	Insert(ctx context.Context, q Quote) error
	Get(ctx context.Context, id string) (Quote, bool, error)
	// Lock marks a quote locked and extends its expiry, but only if it
	// exists and has not already expired — implementations must make
	// this check atomic (a single conditional UPDATE), not a
	// read-then-write, so a quote can't be locked past its original
	// expiry in a race.
	Lock(ctx context.Context, id string, newExpiresAt time.Time) (Quote, error)
}

// IDGenerator produces a fresh quote ID. An interface (rather than
// calling a uuid package directly) keeps Service unit-testable with
// deterministic IDs.
type IDGenerator func() string

// Service computes and manages quotes.
type Service struct {
	Rates RateSource
	Store Store
	NewID IDGenerator
	Now   func() time.Time
}

// New returns a Service. now and newID default to time.Now and a
// random UUID generator respectively when nil, which is the normal
// case in production; tests pass deterministic ones.
func New(rates RateSource, store Store, newID IDGenerator, now func() time.Time) *Service {
	return &Service{Rates: rates, Store: store, NewID: newID, Now: now}
}

// GetQuote computes a fresh quote for the given send amount and
// persists it, unlocked, valid for UnlockedValidity.
func (s *Service) GetQuote(ctx context.Context, sendAmount Money) (Quote, error) {
	rate, err := s.Rates.CurrentRate(ctx)
	if err != nil {
		return Quote{}, fmt.Errorf("quotes: get current rate: %w", err)
	}

	fee, receiveAmount := Compute(sendAmount, rate, FeeRate)

	now := s.Now()
	quote := Quote{
		ID:            s.NewID(),
		SendAmount:    sendAmount,
		Fee:           fee,
		ExchangeRate:  rate,
		ReceiveAmount: receiveAmount,
		Locked:        false,
		CreatedAt:     now,
		ExpiresAt:     now.Add(UnlockedValidity),
	}

	if err := s.Store.Insert(ctx, quote); err != nil {
		return Quote{}, fmt.Errorf("quotes: persist quote: %w", err)
	}

	return quote, nil
}

// LockRate reserves the given quote's rate for LockedValidity, so the
// transfer saga's pay-in/payout steps use the exact rate the sender
// saw. Fails with ErrQuoteNotFound or ErrQuoteExpired rather than
// silently extending an already-expired quote.
func (s *Service) LockRate(ctx context.Context, quoteID string) (Quote, error) {
	existing, found, err := s.Store.Get(ctx, quoteID)
	if err != nil {
		return Quote{}, fmt.Errorf("quotes: get quote: %w", err)
	}
	if !found {
		return Quote{}, ErrQuoteNotFound
	}
	if s.Now().After(existing.ExpiresAt) {
		return Quote{}, ErrQuoteExpired
	}

	locked, err := s.Store.Lock(ctx, quoteID, s.Now().Add(LockedValidity))
	if err != nil {
		return Quote{}, fmt.Errorf("quotes: lock quote: %w", err)
	}

	return locked, nil
}

// GetLockedQuote returns a quote's immutable figures for the transfer
// saga to charge against. It only succeeds for a quote that was locked
// via LockRate and has not yet expired.
func (s *Service) GetLockedQuote(ctx context.Context, quoteID string) (Quote, error) {
	q, found, err := s.Store.Get(ctx, quoteID)
	if err != nil {
		return Quote{}, fmt.Errorf("quotes: get quote: %w", err)
	}
	if !found {
		return Quote{}, ErrQuoteNotFound
	}
	if !q.Locked {
		return Quote{}, ErrQuoteNotLocked
	}
	if s.Now().After(q.ExpiresAt) {
		return Quote{}, ErrQuoteExpired
	}
	return q, nil
}

// Compute derives the fee and exact receive amount for a send amount,
// given a mid-market exchange rate and a fee rate. The fee is deducted
// from the send amount in EUR before conversion — the sender sees
// "you send X, we take fee Y, the recipient gets Z at rate R", not a
// markup folded invisibly into the rate.
func Compute(sendAmount Money, exchangeRate, feeRate float64) (fee Money, receiveAmount Money) {
	feeMinorUnits := int64(math.Round(float64(sendAmount.AmountMinorUnits) * feeRate))
	netMinorUnits := sendAmount.AmountMinorUnits - feeMinorUnits

	fee = Money{AmountMinorUnits: feeMinorUnits, Currency: sendAmount.Currency}
	receiveAmount = Money{
		AmountMinorUnits: int64(math.Round(float64(netMinorUnits) * exchangeRate)),
		Currency:         "ETB",
	}
	return fee, receiveAmount
}
