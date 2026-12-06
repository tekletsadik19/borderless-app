// Package billpay is the bill-payment domain: price an amount in birr in the
// sender's euros, take the money, pay the biller, book the ledger, and finish
// whatever a crash left half done, without taking money twice.
package billpay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/billpay/internal/biller"
)

// Limits and price. The fee is a flat 1% of the euro price, rounded up.
const (
	FeeRate       = 0.01
	MinETB  int64 = 50_00      // 50.00 birr
	MaxETB  int64 = 500_000_00 // 500,000.00 birr
)

// Stage of a payment. It only moves forward.
type Stage string

// The stages.
const (
	Pending Stage = "PENDING" // nothing done yet
	Held    Stage = "HELD"    // wallet debited
	Billed  Stage = "BILLED"  // biller paid
	Paid    Stage = "PAID"    // ledger booked: done
	Failed  Stage = "FAILED"  // nothing left taken
)

// Open says whether the payment still has work to do.
func (s Stage) Open() bool { return s == Pending || s == Held || s == Billed }

// Failure codes shown to the app.
const (
	InsufficientFunds = "INSUFFICIENT_FUNDS"
	PriceChanged      = "PRICE_CHANGED"
	BillerDeclined    = "BILLER_DECLINED"
	WalletRefused     = "WALLET_REFUSED"
)

// Payment is one bill payment.
type Payment struct {
	ID, UserID, Key           string
	BillerID, Reference       string
	ConfirmedName             string
	AmountETB, PayEUR, FeeEUR int64
	Rate                      float64
	Stage                     Stage
	FailureReason             string
	BillerTxn, VoucherCode    string
	CreatedAt                 time.Time
}

// Quote is a price.
type Quote struct {
	AmountETB, FeeEUR, PayEUR int64
	Rate                      float64
}

// Errors.
var (
	ErrInvalid    = errors.New("billpay: invalid request")
	ErrUnknown    = errors.New("billpay: unknown biller")
	ErrKeyReused  = errors.New("billpay: idempotency key was used for a different payment")
	ErrNotFound   = errors.New("billpay: not found")
	ErrPriceMoved = errors.New("billpay: price moved above max_pay")
)

// WalletResult is a wallet move's outcome.
type WalletResult struct {
	Settled bool
	Reason  string
}

// Wallet holds and releases the sender's euros.
type Wallet interface {
	Hold(ctx context.Context, user, key string, eurMinor int64) (WalletResult, error)
	Release(ctx context.Context, user, key string, eurMinor int64) (WalletResult, error)
}

// Entry is one ledger line (EUR).
type Entry struct {
	AccountID              string
	AmountMinor            int64
	Debit                  bool
	RequireSufficientFunds bool
	Key                    string
}

// Ledger books double-entry postings.
type Ledger interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	Post(ctx context.Context, txID string, entries []Entry) error
}

// Rates gives ETB per EUR.
type Rates interface {
	Rate(ctx context.Context) (float64, error)
}

// Store persists payments.
type Store interface {
	// Insert stores p, or returns the payment already stored under the same
	// (user, key) with created=false.
	Insert(ctx context.Context, p Payment) (stored Payment, created bool, err error)
	Get(ctx context.Context, user, id string) (Payment, error)
	List(ctx context.Context, user string, limit int) ([]Payment, error)
	// Advance moves a payment from one stage to another, once. It returns
	// false if the payment was no longer at from (another replica moved it).
	Advance(ctx context.Context, id string, from, to Stage, set Update) (bool, error)
	// ClaimOpen leases open payments older than age for the sweeper.
	ClaimOpen(ctx context.Context, age, lease time.Duration, limit int) ([]Payment, error)
	Reload(ctx context.Context, id string) (Payment, error)
}

// Update carries the fields a stage change records.
type Update struct{ FailureReason, BillerTxn, VoucherCode string }

// Service is bill pay.
type Service struct {
	Store  Store
	Wallet Wallet
	Ledger Ledger
	Rates  Rates
	Biller biller.Adapter
	Logger *slog.Logger
}

// Price is the euro price of an amount in birr at the current rate.
func (s *Service) Price(ctx context.Context, amountETB int64) (Quote, error) {
	if amountETB < MinETB || amountETB > MaxETB {
		return Quote{}, fmt.Errorf("%w: amount must be between %d and %d birr", ErrInvalid, MinETB/100, MaxETB/100)
	}
	rate, err := s.Rates.Rate(ctx)
	if err != nil {
		return Quote{}, fmt.Errorf("rate: %w", err)
	}
	return price(amountETB, rate), nil
}

func price(amountETB int64, rate float64) Quote {
	base := int64(math.Ceil(float64(amountETB) / rate))
	fee := int64(math.Ceil(float64(base) * FeeRate))
	return Quote{AmountETB: amountETB, FeeEUR: fee, PayEUR: base + fee, Rate: rate}
}

func (s *Service) known(ctx context.Context, id string) error {
	bs, err := s.Biller.Billers(ctx)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if b.ID == id {
			return nil
		}
	}
	return ErrUnknown
}

// Request is a payment to make.
type Request struct {
	User, Key, BillerID, Reference, ConfirmedName string
	AmountETB, MaxPayEUR                          int64
}

// Pay starts a payment and drives it as far as it will go now. The returned
// payment may still be open if the biller was slow: the sweeper finishes it.
func (s *Service) Pay(ctx context.Context, r Request) (Payment, error) {
	r.Reference, r.ConfirmedName = strings.TrimSpace(r.Reference), strings.TrimSpace(r.ConfirmedName)
	if r.User == "" || r.Key == "" || r.Reference == "" || r.ConfirmedName == "" || r.MaxPayEUR <= 0 {
		return Payment{}, ErrInvalid
	}
	if err := s.known(ctx, r.BillerID); err != nil {
		return Payment{}, err
	}
	q, err := s.Price(ctx, r.AmountETB)
	if err != nil {
		return Payment{}, err
	}
	p := Payment{
		ID: uuid.NewString(), UserID: r.User, Key: r.Key, BillerID: r.BillerID, Reference: r.Reference, ConfirmedName: r.ConfirmedName,
		AmountETB: r.AmountETB, PayEUR: q.PayEUR, FeeEUR: q.FeeEUR, Rate: q.Rate, Stage: Pending,
	}
	if q.PayEUR > r.MaxPayEUR {
		// Refused before anything is stored or taken; the app re-quotes.
		return Payment{}, ErrPriceMoved
	}
	stored, created, err := s.Store.Insert(ctx, p)
	if err != nil {
		return Payment{}, err
	}
	if !created {
		// A retry. It must be the same payment; the stored price stands.
		if stored.BillerID != r.BillerID || stored.Reference != r.Reference || stored.AmountETB != r.AmountETB {
			return Payment{}, ErrKeyReused
		}
	}
	got, err := s.Drive(ctx, stored)
	if err != nil && got.Stage.Open() {
		// The payment exists and the sweeper will finish it (a slow biller,
		// a wallet blip). The sender sees PENDING, not an error, so they do
		// not pay again.
		s.Logger.Warn("bill payment left open for the sweeper", "payment", got.ID, "stage", got.Stage, "error", err)
		return got, nil
	}
	return got, err
}

// Drive runs the payment's remaining steps. Every step is idempotent, so it
// is safe to call again on any open payment, from any replica.
func (s *Service) Drive(ctx context.Context, p Payment) (Payment, error) {
	for p.Stage.Open() {
		var err error
		prev := p.Stage
		switch p.Stage {
		case Pending:
			err = s.hold(ctx, p)
		case Held:
			err = s.payBiller(ctx, p)
		case Billed:
			err = s.book(ctx, p)
		}
		fresh, rerr := s.Store.Reload(ctx, p.ID)
		if rerr != nil {
			return p, rerr
		}
		p = fresh
		if err != nil {
			return p, err
		}
		if p.Stage == prev {
			return p, nil // another replica holds it
		}
	}
	return p, nil
}

func (s *Service) hold(ctx context.Context, p Payment) error {
	res, err := s.Wallet.Hold(ctx, p.UserID, p.ID+":hold", p.PayEUR)
	if err != nil {
		return err
	}
	if res.Settled {
		_, err = s.Store.Advance(ctx, p.ID, Pending, Held, Update{})
		return err
	}
	reason := WalletRefused
	if res.Reason == "INSUFFICIENT_FUNDS" {
		reason = InsufficientFunds
	}
	_, err = s.Store.Advance(ctx, p.ID, Pending, Failed, Update{FailureReason: reason})
	return err
}

func (s *Service) payBiller(ctx context.Context, p Payment) error {
	res, err := s.Biller.Pay(ctx, p.BillerID, p.Reference, p.AmountETB, p.ID)
	switch {
	case err == nil:
		_, err = s.Store.Advance(ctx, p.ID, Held, Billed, Update{BillerTxn: res.TxnID, VoucherCode: res.VoucherCode})
		return err
	case errors.Is(err, biller.ErrDeclined):
		// A final no: the biller took nothing, so give the euros back.
		if r, rerr := s.Wallet.Release(ctx, p.UserID, p.ID+":release", p.PayEUR); rerr != nil {
			return rerr
		} else if !r.Settled {
			return fmt.Errorf("wallet refused the release: %s", r.Reason)
		}
		_, err = s.Store.Advance(ctx, p.ID, Held, Failed, Update{FailureReason: BillerDeclined})
		return err
	default:
		// Unknown outcome (timeout): never refund blindly. Stay HELD; the
		// sweeper asks the biller again with the same key.
		return fmt.Errorf("biller outcome unknown: %w", err)
	}
}

// book moves the held euros to the biller's settlement account and our fee.
func (s *Service) book(ctx context.Context, p Payment) error {
	owner := func(t, name, cur, typ string) (string, error) {
		return s.Ledger.EnsureAccount(ctx, t, deterministicUUID(name), cur, typ)
	}
	inflight, err := owner("user", "user:"+p.UserID, "EUR", "suspense")
	if err != nil {
		return err
	}
	settle, err := owner("partner", "partner:biller-"+p.BillerID, "EUR", "settlement")
	if err != nil {
		return err
	}
	fee, err := owner("internal", "internal:fee-revenue", "EUR", "revenue")
	if err != nil {
		return err
	}
	entries := []Entry{
		{AccountID: inflight, AmountMinor: p.PayEUR, Debit: true, RequireSufficientFunds: true, Key: p.ID + ":sender"},
		{AccountID: settle, AmountMinor: p.PayEUR - p.FeeEUR, Key: p.ID + ":biller"},
	}
	if p.FeeEUR > 0 {
		entries = append(entries, Entry{AccountID: fee, AmountMinor: p.FeeEUR, Key: p.ID + ":fee"})
	}
	if err := s.Ledger.Post(ctx, deterministicUUID("tx:billpay:"+p.ID), entries); err != nil {
		return err
	}
	_, err = s.Store.Advance(ctx, p.ID, Billed, Paid, Update{})
	return err
}

// Sweep finishes open payments older than age. It returns how many reached a
// final stage. An outcome that stays unknown is logged, not refunded.
func (s *Service) Sweep(ctx context.Context, age time.Duration) (int, error) {
	open, err := s.Store.ClaimOpen(ctx, age, 2*time.Minute, 50)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, p := range open {
		got, err := s.Drive(ctx, p)
		if err != nil {
			s.Logger.Warn("open bill payment not finished", "payment", p.ID, "stage", got.Stage, "age", time.Since(p.CreatedAt).Round(time.Second), "error", err)
			continue
		}
		if !got.Stage.Open() {
			done++
		}
	}
	return done, nil
}

// ConfirmName asks the biller who owns the reference.
func (s *Service) ConfirmName(ctx context.Context, billerID, reference string) (string, error) {
	if err := s.known(ctx, billerID); err != nil {
		return "", err
	}
	name, err := s.Biller.Lookup(ctx, billerID, strings.TrimSpace(reference))
	if errors.Is(err, biller.ErrNotFound) {
		return "", ErrNotFound
	}
	return name, err
}

// Billers lists the billers.
func (s *Service) Billers(ctx context.Context) ([]biller.Biller, error) { return s.Biller.Billers(ctx) }

var ledgerNamespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8") // uuid.NameSpaceURL, as transfers uses

func deterministicUUID(name string) string {
	return uuid.NewSHA1(ledgerNamespace, []byte("borderless:"+name)).String()
}
