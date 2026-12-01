// Package wallet is the domain of a user's money: what they hold in each
// currency, how it got there, and the moves the app makes on it.
//
// The ledger is the book. Every move is a balanced double-entry posting
// under an idempotency key derived from (user, reference), so a retry
// never moves money twice. This package orchestrates those postings and
// keeps the history the app shows. It depends on ports only, so the rules
// here are unit-tested without a database or a network.
package wallet

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
)

// Money is an amount in minor units of one currency.
type Money struct {
	Currency         string
	AmountMinorUnits int64
}

// Method is how money gets into a wallet.
type Method string

// Method values.
const (
	MethodBank Method = "bank"
	MethodCard Method = "card"
)

// Kind is what a history row records.
type Kind string

// Kind values. Debit is recorded so a replayed key can be recognised, but
// the app's history does not list it (transfers have their own history).
const (
	KindTopUp      Kind = "top_up"
	KindDebit      Kind = "debit"
	KindRefund     Kind = "refund"
	KindConversion Kind = "conversion"
)

// Entry is one row of wallet history.
type Entry struct {
	UserID    string
	Reference string
	Kind      Kind
	Method    Method
	Money     Money // what moved; for a conversion, what was given up
	Counter   Money // for a conversion, what was received
	CreatedAt time.Time
}

// Failure reasons a move can end with. Stable codes, not free text.
const (
	ReasonInsufficientFunds = "INSUFFICIENT_FUNDS"
	ReasonDeclined          = "DECLINED"
	ReasonPartnerDown       = "PARTNER_UNREACHABLE"
	ReasonRateMismatch      = "RATE_MISMATCH"
)

var (
	// ErrInvalid is returned for a request that is malformed on its face.
	ErrInvalid = errors.New("wallet: invalid request")
	// ErrKeyReused is returned when an idempotency key was already used for
	// a different move: a client bug that must not silently succeed.
	ErrKeyReused = errors.New("wallet: idempotency key reused for a different request")
	// ErrLedgerInsufficientFunds is what the Ledger port returns when a
	// guarded debit would overdraw the account.
	ErrLedgerInsufficientFunds = errors.New("wallet: ledger: insufficient funds")
)

// Settings that belong to the server, never the client.
const (
	// CardFeeBasisPoints is the card processor's price in this simulation (1%).
	CardFeeBasisPoints = 100
	// ConvertFeeBasisPoints is taken from the amount converted before the rate (0.5%).
	ConvertFeeBasisPoints = 50
	// MaxMoveMinorUnits caps one move (500,000.00 in any currency here).
	MaxMoveMinorUnits = 50_000_000
)

// simulatedETBRate is a stand-in mid-market rate to birr, used only to
// check a conversion until quotes-fx serves real rates. It mirrors the
// app's stand-in table so the two agree.
var simulatedETBRate = map[string]float64{"EUR": 165, "USD": 142, "GBP": 192, "SEK": 14.9, "NOK": 14.2}

// Supported reports whether the wallet holds this currency.
func Supported(currency string) bool { _, ok := simulatedETBRate[currency]; return ok }

// ---- Ports ----

// LedgerEntry is one leg of a posting.
type LedgerEntry struct {
	AccountID              string
	Amount                 Money
	Debit                  bool
	IdempotencyKey         string
	RequireSufficientFunds bool
}

// Ledger is the book of record.
type Ledger interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	// Post posts balanced entries atomically. Returns ErrLedgerInsufficientFunds
	// when a guarded debit would overdraw.
	Post(ctx context.Context, transactionID string, entries []LedgerEntry) error
	// Balances returns the owner's balance per currency for one account type.
	Balances(ctx context.Context, ownerType, ownerID, accountType string) ([]Money, error)
}

// PayInResult is the outcome of collecting money from a partner.
type PayInResult struct {
	Settled   bool
	Reason    string // set when not Settled
	Simulated bool
}

// PayIn collects money from the user's bank or card.
type PayIn interface {
	Collect(ctx context.Context, idempotencyKey, partnerID string, amount Money) (PayInResult, error)
}

// Store persists wallet history.
type Store interface {
	Find(ctx context.Context, userID, reference string) (Entry, bool, error)
	// Insert records an entry; a row with the same (user, reference) is left alone.
	Insert(ctx context.Context, e Entry) error
	// List returns the user's top-ups, conversions and refunds, newest first.
	List(ctx context.Context, userID string, limit int) ([]Entry, error)
}

// ---- Service ----

// Service orchestrates the wallet.
type Service struct {
	ledger Ledger
	payIn  PayIn
	store  Store
	now    func() time.Time
}

// New returns a Service. now may be nil.
func New(l Ledger, p PayIn, s Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{ledger: l, payIn: p, store: s, now: now}
}

// Result is the outcome of a money move.
type Result struct {
	Settled   bool
	Reason    string
	Balance   Money // balance after, in the (first) currency of the move
	Balance2  Money // for a conversion, the target currency balance
	Charged   Money // for a top-up, what the payer is charged
	Simulated bool
}

// CoreCurrencies are the wallets every user has from the first day. They are
// always reported, with 0 until money moves, so a client never has to tell
// "no balance" from "an account that hasn't been touched yet".
var CoreCurrencies = []string{"EUR", "USD"}

// Balances returns what the user holds. The core currencies come first, in a
// fixed order, zero-filled when the ledger has no account for them; any other
// currency the user has used follows, sorted by code. The order is stable so
// clients can render it as is.
func (s *Service) Balances(ctx context.Context, userID string) ([]Money, error) {
	held, err := s.ledger.Balances(ctx, "user", ownerUUID("user:"+userID), "wallet")
	if err != nil {
		return nil, err
	}
	byCurrency := make(map[string]int64, len(held))
	for _, m := range held {
		byCurrency[m.Currency] += m.AmountMinorUnits
	}
	out := make([]Money, 0, len(byCurrency)+len(CoreCurrencies))
	for _, c := range CoreCurrencies {
		out = append(out, Money{Currency: c, AmountMinorUnits: byCurrency[c]})
		delete(byCurrency, c)
	}
	others := make([]string, 0, len(byCurrency))
	for c := range byCurrency {
		others = append(others, c)
	}
	sort.Strings(others)
	for _, c := range others {
		out = append(out, Money{Currency: c, AmountMinorUnits: byCurrency[c]})
	}
	return out, nil
}

// History returns top-ups, conversions and refunds, newest first.
func (s *Service) History(ctx context.Context, userID string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	return s.store.List(ctx, userID, limit)
}

// TopUp collects amount (plus any fee) from the partner, then credits the wallet.
func (s *Service) TopUp(ctx context.Context, userID, key string, method Method, amount Money) (Result, error) {
	if err := validMove(key, amount); err != nil {
		return Result{}, err
	}
	if method != MethodBank && method != MethodCard {
		return Result{}, fmt.Errorf("%w: unknown top-up method %q", ErrInvalid, method)
	}
	fee := int64(0)
	if method == MethodCard {
		fee = bps(amount.AmountMinorUnits, CardFeeBasisPoints)
	}
	charged := Money{amount.Currency, amount.AmountMinorUnits + fee}

	want := Entry{UserID: userID, Reference: key, Kind: KindTopUp, Method: method, Money: amount}
	if res, done, err := s.replay(ctx, want, amount.Currency); done || err != nil {
		res.Charged = charged
		return res, err
	}

	partner := "sepa_demo_bank"
	if method == MethodCard {
		partner = "card_demo"
	}
	pay, err := s.payIn.Collect(ctx, "wallet-topup:"+userID+":"+key, partner, charged)
	if err != nil {
		return Result{}, fmt.Errorf("wallet: collect pay-in: %w", err)
	}
	if !pay.Settled {
		return Result{Reason: pay.Reason, Charged: charged, Simulated: pay.Simulated}, nil
	}

	wallet, err := s.account(ctx, "user", "user:"+userID, amount.Currency, "wallet")
	if err != nil {
		return Result{}, err
	}
	funding, err := s.account(ctx, "internal", "internal:funding", amount.Currency, "settlement")
	if err != nil {
		return Result{}, err
	}
	entries := []LedgerEntry{
		{AccountID: funding, Amount: charged, Debit: true, IdempotencyKey: "topup:" + userID + ":" + key + ":funding"},
		{AccountID: wallet, Amount: amount, IdempotencyKey: "topup:" + userID + ":" + key + ":wallet"},
	}
	if fee > 0 {
		revenue, err := s.account(ctx, "internal", "internal:topup-fees", amount.Currency, "revenue")
		if err != nil {
			return Result{}, err
		}
		entries = append(entries, LedgerEntry{AccountID: revenue, Amount: Money{amount.Currency, fee}, IdempotencyKey: "topup:" + userID + ":" + key + ":fee"})
	}
	if err := s.ledger.Post(ctx, txID("topup", userID, key), entries); err != nil {
		return Result{}, fmt.Errorf("wallet: post top-up: %w", err)
	}
	want.CreatedAt = s.now()
	if err := s.store.Insert(ctx, want); err != nil {
		return Result{}, err
	}
	bal, err := s.balance(ctx, userID, amount.Currency)
	return Result{Settled: true, Balance: bal, Charged: charged, Simulated: pay.Simulated}, err
}

// Debit takes money for a transfer out of the wallet into the user's own
// in-flight (suspense) account, where a refund can return it from.
func (s *Service) Debit(ctx context.Context, userID, key string, amount Money) (Result, error) {
	if err := validMove(key, amount); err != nil {
		return Result{}, err
	}
	want := Entry{UserID: userID, Reference: key, Kind: KindDebit, Money: amount}
	if res, done, err := s.replay(ctx, want, amount.Currency); done || err != nil {
		return res, err
	}
	wallet, err := s.account(ctx, "user", "user:"+userID, amount.Currency, "wallet")
	if err != nil {
		return Result{}, err
	}
	inFlight, err := s.account(ctx, "user", "user:"+userID, amount.Currency, "suspense")
	if err != nil {
		return Result{}, err
	}
	err = s.ledger.Post(ctx, txID("debit", userID, key), []LedgerEntry{
		{AccountID: wallet, Amount: amount, Debit: true, IdempotencyKey: "debit:" + userID + ":" + key + ":wallet", RequireSufficientFunds: true},
		{AccountID: inFlight, Amount: amount, IdempotencyKey: "debit:" + userID + ":" + key + ":inflight"},
	})
	if errors.Is(err, ErrLedgerInsufficientFunds) {
		bal, _ := s.balance(ctx, userID, amount.Currency)
		return Result{Reason: ReasonInsufficientFunds, Balance: bal}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("wallet: post debit: %w", err)
	}
	want.CreatedAt = s.now()
	if err := s.store.Insert(ctx, want); err != nil {
		return Result{}, err
	}
	bal, err := s.balance(ctx, userID, amount.Currency)
	return Result{Settled: true, Balance: bal}, err
}

// Refund returns money taken for a transfer. It can return no more than the
// user has in flight, so a client cannot mint money by refunding without a debit.
func (s *Service) Refund(ctx context.Context, userID, key string, amount Money) (Result, error) {
	if err := validMove(key, amount); err != nil {
		return Result{}, err
	}
	want := Entry{UserID: userID, Reference: key, Kind: KindRefund, Money: amount}
	if res, done, err := s.replay(ctx, want, amount.Currency); done || err != nil {
		return res, err
	}
	wallet, err := s.account(ctx, "user", "user:"+userID, amount.Currency, "wallet")
	if err != nil {
		return Result{}, err
	}
	inFlight, err := s.account(ctx, "user", "user:"+userID, amount.Currency, "suspense")
	if err != nil {
		return Result{}, err
	}
	err = s.ledger.Post(ctx, txID("refund", userID, key), []LedgerEntry{
		{AccountID: inFlight, Amount: amount, Debit: true, IdempotencyKey: "refund:" + userID + ":" + key + ":inflight", RequireSufficientFunds: true},
		{AccountID: wallet, Amount: amount, IdempotencyKey: "refund:" + userID + ":" + key + ":wallet"},
	})
	if errors.Is(err, ErrLedgerInsufficientFunds) {
		bal, _ := s.balance(ctx, userID, amount.Currency)
		return Result{Reason: ReasonInsufficientFunds, Balance: bal}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("wallet: post refund: %w", err)
	}
	want.CreatedAt = s.now()
	if err := s.store.Insert(ctx, want); err != nil {
		return Result{}, err
	}
	bal, err := s.balance(ctx, userID, amount.Currency)
	return Result{Settled: true, Balance: bal}, err
}

// Convert swaps from for to between the user's own balances, after checking
// to against the server's own rate.
func (s *Service) Convert(ctx context.Context, userID, key string, from, to Money) (Result, error) {
	if err := validMove(key, from); err != nil {
		return Result{}, err
	}
	if !Supported(to.Currency) || to.AmountMinorUnits <= 0 || to.Currency == from.Currency {
		return Result{}, fmt.Errorf("%w: cannot convert %s to %s", ErrInvalid, from.Currency, to.Currency)
	}
	want := Entry{UserID: userID, Reference: key, Kind: KindConversion, Money: from, Counter: to}
	if res, done, err := s.replayConversion(ctx, want); done || err != nil {
		return res, err
	}
	// The app takes the fee from the amount, then applies the rate; allow one
	// minor unit of rounding either way and nothing more.
	expected := ExpectedConversion(from, to.Currency)
	if abs64(to.AmountMinorUnits-expected) > 1 {
		return Result{Reason: ReasonRateMismatch}, nil
	}

	fromWallet, err := s.account(ctx, "user", "user:"+userID, from.Currency, "wallet")
	if err != nil {
		return Result{}, err
	}
	toWallet, err := s.account(ctx, "user", "user:"+userID, to.Currency, "wallet")
	if err != nil {
		return Result{}, err
	}
	fxFrom, err := s.account(ctx, "internal", "internal:fx", from.Currency, "settlement")
	if err != nil {
		return Result{}, err
	}
	fxTo, err := s.account(ctx, "internal", "internal:fx", to.Currency, "settlement")
	if err != nil {
		return Result{}, err
	}
	// Each currency nets to zero on its own: the wallet gives up `from` to the
	// fx account (which keeps the fee as margin), and the fx account pays out `to`.
	err = s.ledger.Post(ctx, txID("convert", userID, key), []LedgerEntry{
		{AccountID: fromWallet, Amount: from, Debit: true, IdempotencyKey: "convert:" + userID + ":" + key + ":from-wallet", RequireSufficientFunds: true},
		{AccountID: fxFrom, Amount: from, IdempotencyKey: "convert:" + userID + ":" + key + ":from-fx"},
		{AccountID: fxTo, Amount: to, Debit: true, IdempotencyKey: "convert:" + userID + ":" + key + ":to-fx"},
		{AccountID: toWallet, Amount: to, IdempotencyKey: "convert:" + userID + ":" + key + ":to-wallet"},
	})
	if errors.Is(err, ErrLedgerInsufficientFunds) {
		return Result{Reason: ReasonInsufficientFunds}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("wallet: post conversion: %w", err)
	}
	want.CreatedAt = s.now()
	if err := s.store.Insert(ctx, want); err != nil {
		return Result{}, err
	}
	return s.conversionResult(ctx, userID, from, to)
}

// ExpectedConversion is what the server expects the user to receive for
// converting from into currency: the fee comes off first, then the rate.
func ExpectedConversion(from Money, currency string) int64 {
	fee := bps(from.AmountMinorUnits, ConvertFeeBasisPoints)
	rate := simulatedETBRate[from.Currency] / simulatedETBRate[currency]
	return int64(math.Round(float64(from.AmountMinorUnits-fee) * rate))
}

// ---- helpers ----

// replay answers a retried key. done=true means the move was already made
// (return res); a key used for a different move is an error.
func (s *Service) replay(ctx context.Context, want Entry, currency string) (Result, bool, error) {
	got, found, err := s.store.Find(ctx, want.UserID, want.Reference)
	if err != nil {
		return Result{}, false, err
	}
	if !found {
		return Result{}, false, nil
	}
	if got.Kind != want.Kind || got.Method != want.Method || got.Money != want.Money {
		return Result{}, false, ErrKeyReused
	}
	bal, err := s.balance(ctx, want.UserID, currency)
	return Result{Settled: true, Balance: bal, Simulated: want.Kind == KindTopUp}, true, err
}

func (s *Service) replayConversion(ctx context.Context, want Entry) (Result, bool, error) {
	got, found, err := s.store.Find(ctx, want.UserID, want.Reference)
	if err != nil || !found {
		return Result{}, false, err
	}
	if got.Kind != KindConversion || got.Money != want.Money || got.Counter != want.Counter {
		return Result{}, false, ErrKeyReused
	}
	res, err := s.conversionResult(ctx, want.UserID, want.Money, want.Counter)
	return res, true, err
}

func (s *Service) conversionResult(ctx context.Context, userID string, from, to Money) (Result, error) {
	a, err := s.balance(ctx, userID, from.Currency)
	if err != nil {
		return Result{}, err
	}
	b, err := s.balance(ctx, userID, to.Currency)
	return Result{Settled: true, Balance: a, Balance2: b}, err
}

func (s *Service) balance(ctx context.Context, userID, currency string) (Money, error) {
	all, err := s.Balances(ctx, userID)
	if err != nil {
		return Money{}, err
	}
	for _, m := range all {
		if m.Currency == currency {
			return m, nil
		}
	}
	return Money{Currency: currency}, nil
}

func (s *Service) account(ctx context.Context, ownerType, ownerName, currency, accountType string) (string, error) {
	id, err := s.ledger.EnsureAccount(ctx, ownerType, ownerUUID(ownerName), currency, accountType)
	if err != nil {
		return "", fmt.Errorf("wallet: ensure %s account: %w", accountType, err)
	}
	return id, nil
}

func validMove(key string, amount Money) error {
	switch {
	case key == "":
		return fmt.Errorf("%w: idempotency key is required", ErrInvalid)
	case !Supported(amount.Currency):
		return fmt.Errorf("%w: unsupported currency %q", ErrInvalid, amount.Currency)
	case amount.AmountMinorUnits <= 0 || amount.AmountMinorUnits > MaxMoveMinorUnits:
		return fmt.Errorf("%w: amount out of range", ErrInvalid)
	}
	return nil
}

// bps returns amount * basisPoints / 10000, rounded half up.
func bps(amount, basisPoints int64) int64 { return (amount*basisPoints + 5_000) / 10_000 }

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// namespace makes ledger owner and transaction IDs deterministic: the same
// scheme the savings service and the transfers saga use, so a user's wallet
// here is the very ledger account they debit.
var namespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8") // uuid.NameSpaceURL

func ownerUUID(name string) string {
	return uuid.NewSHA1(namespace, []byte("borderless:"+name)).String()
}

func txID(kind, userID, key string) string {
	return uuid.NewSHA1(namespace, []byte("borderless:tx:wallet:"+kind+":"+userID+":"+key)).String()
}
