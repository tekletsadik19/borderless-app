// Package savings is the domain core of the Savings feature: moving
// money between a user's Wallet and Savings, and crediting variable
// yield on the Savings balance. It depends only on the small ports
// declared here (Repository, Ledger, Yield, Screener), so every rule
// is unit-testable without a database or a network.
//
// Money safety rules this package enforces:
//   - Every move carries an idempotency key; a retry returns the stored
//     result and never moves money twice.
//   - A move is recorded PENDING before any money moves and finishes
//     SETTLED or FAILED. A crashed move stays PENDING and is resumed by
//     the caller's retry; every step below it is itself idempotent.
//   - Money is integer minor units. Yield is floored, never rounded up.
package savings

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
)

// Money is an integer amount in minor units, never a float.
type Money struct {
	AmountMinorUnits int64
	Currency         string // ISO 4217
}

// MoveKind is the direction of a move relative to Savings.
type MoveKind string

// MoveKind values.
const (
	MoveDeposit  MoveKind = "deposit"  // Wallet -> Savings
	MoveWithdraw MoveKind = "withdraw" // Savings -> Wallet
)

// MoveStatus is the lifecycle state of a Move.
type MoveStatus string

// MoveStatus values.
const (
	MovePending MoveStatus = "pending"
	MoveSettled MoveStatus = "settled"
	MoveFailed  MoveStatus = "failed"
)

// Stable failure reasons returned to callers; clients branch on these,
// so they are part of the API.
const (
	ReasonInsufficientFunds = "INSUFFICIENT_FUNDS"
	ReasonPartnerDown       = "PARTNER_UNREACHABLE"
	ReasonDeclined          = "DECLINED"
	ReasonAccountFrozen     = "ACCOUNT_FROZEN"
)

// Errors callers can branch on.
var (
	ErrInvalidAmount        = errors.New("savings: amount must be positive")
	ErrUnsupportedCurrency  = errors.New("savings: currency not supported")
	ErrMissingKey           = errors.New("savings: idempotency key required")
	ErrInsufficientFunds    = errors.New("savings: insufficient savings balance")
	ErrKeyReusedWithChanges = errors.New("savings: idempotency key reused with a different request")
)

// Account is one user's Savings balance in one currency.
type Account struct {
	ID           string
	UserID       string
	Currency     string
	Balance      int64 // minor units
	YieldEnabled bool
}

// Move is one deposit or withdrawal.
type Move struct {
	ID             string
	AccountID      string
	IdempotencyKey string
	Kind           MoveKind
	Amount         Money
	Status         MoveStatus
	FailureReason  string
}

// PendingMove is a Move together with its owner.
type PendingMove struct {
	Move
	UserID string
}

// Credit is one day's yield credited to an account.
type Credit struct {
	Date   string // YYYY-MM-DD, UTC
	Amount int64  // minor units
}

// Repository is the persistence boundary.
type Repository interface {
	// EnsureAccount returns the user's account for currency, creating it.
	EnsureAccount(ctx context.Context, userID, currency string) (Account, error)
	// FindAccount returns the account, or found=false.
	FindAccount(ctx context.Context, userID, currency string) (acct Account, found bool, err error)
	// BeginMove records a PENDING move, or returns the existing one for
	// (account, idempotency key) with created=false. For a withdrawal it
	// atomically reserves the amount from the balance and returns
	// ErrInsufficientFunds if the balance cannot cover it. A repeated key
	// whose kind or amount differ returns ErrKeyReusedWithChanges.
	BeginMove(ctx context.Context, m Move) (stored Move, created bool, err error)
	// FinishMove sets the final status and applies the balance effect
	// atomically: a settled deposit adds the amount, a failed withdrawal
	// releases its reservation. Finishing an already-finished move is a
	// no-op that returns the stored account.
	FinishMove(ctx context.Context, moveID string, settled bool, reason string) (Account, error)
	// SetYieldEnabled toggles yield on an account.
	SetYieldEnabled(ctx context.Context, accountID string, enabled bool) error
	// ApplyCredit records the day's credit and adds it to the balance in
	// one transaction. applied=false means that day was already credited.
	ApplyCredit(ctx context.Context, accountID, date string, amount int64, rateBps int32) (applied bool, err error)
	// RecentCredits returns the newest credits first.
	RecentCredits(ctx context.Context, accountID string, limit int) ([]Credit, error)
	// EarnedSince sums credits with date >= fromDate (YYYY-MM-DD).
	EarnedSince(ctx context.Context, accountID, fromDate string) (int64, error)
	// PendingMoves lists moves still PENDING that were created before
	// olderThan, oldest first, with the owning user.
	PendingMoves(ctx context.Context, olderThan time.Time, limit int) ([]PendingMove, error)
	// TotalBalance sums every account's balance in currency, including
	// amounts reserved by pending withdrawals.
	TotalBalance(ctx context.Context, currency string) (int64, error)
	// AccrualCandidates lists accounts with a positive balance and yield on.
	AccrualCandidates(ctx context.Context, currency string) ([]Account, error)
}

// LedgerEntry is one leg of a posting. Debit takes money out of the
// account, credit puts it in, matching the transfers saga.
type LedgerEntry struct {
	AccountID      string
	Amount         Money
	Debit          bool
	IdempotencyKey string
	// RequireSufficientFunds (debits only) makes the ledger reject the
	// posting with ErrLedgerInsufficientFunds instead of overdrawing.
	RequireSufficientFunds bool
}

// ErrLedgerInsufficientFunds is what a Ledger returns when a guarded
// debit would overdraw its account.
var ErrLedgerInsufficientFunds = errors.New("savings: ledger: insufficient funds")

// Ledger is the double-entry ledger boundary.
type Ledger interface {
	EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error)
	Post(ctx context.Context, transactionID string, entries []LedgerEntry) error
}

// YieldResult is the yield partner's answer to a deposit or redeem.
type YieldResult struct {
	Settled       bool
	FailureReason string
	Simulated     bool
}

// Rate is the partner's current variable rate.
type Rate struct {
	AnnualBasisPoints int32
	AsOfUnix          int64
	Simulated         bool
}

// Yield is the yield partner boundary (see partner-adapters).
type Yield interface {
	Deposit(ctx context.Context, key string, amount Money) (YieldResult, error)
	Redeem(ctx context.Context, key string, amount Money) (YieldResult, error)
	Rate(ctx context.Context, currency string) (Rate, error)
	// Balance is what the partner says it holds for us in currency.
	Balance(ctx context.Context, currency string) (int64, error)
}

// Screener asks compliance whether a move may proceed.
type Screener interface {
	// Screen returns blocked=true when the user or move is held.
	Screen(ctx context.Context, userID, moveID string, amount Money) (blocked bool, err error)
}

// Config is the service's fixed settings.
type Config struct {
	PartnerID  string   // yield partner, e.g. "sim_yield"
	Currencies []string // supported currencies; v1 is EUR only
	DaysInYear int64    // day-count basis for daily accrual
	// EnforceWalletFunds makes a deposit fail with INSUFFICIENT_FUNDS
	// when the user's ledger wallet cannot cover it. Turn it off only
	// where wallets are not funded through the ledger yet (local dev).
	EnforceWalletFunds bool
}

// Service orchestrates Savings.
type Service struct {
	repo     Repository
	ledger   Ledger
	yield    Yield
	screener Screener
	cfg      Config
	now      func() time.Time
}

// New returns a Service. now may be nil (defaults to time.Now).
func New(repo Repository, ledger Ledger, yield Yield, screener Screener, cfg Config, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	if cfg.DaysInYear == 0 {
		cfg.DaysInYear = 365
	}
	return &Service{repo: repo, ledger: ledger, yield: yield, screener: screener, cfg: cfg, now: now}
}

func (s *Service) supports(currency string) bool {
	for _, c := range s.cfg.Currencies {
		if c == currency {
			return true
		}
	}
	return false
}

// Overview is what the Savings screen shows.
type Overview struct {
	Balance         Money
	Rate            Rate // zero AsOfUnix means the rate is currently unavailable
	EarnedThisMonth Money
	RecentCredits   []Credit
	YieldEnabled    bool
}

// Overview returns the user's Savings. A user with no account yet has a
// zero balance; reading never creates an account. If the partner rate
// cannot be fetched the overview still returns, with no rate.
func (s *Service) Overview(ctx context.Context, userID, currency string) (Overview, error) {
	if !s.supports(currency) {
		return Overview{}, ErrUnsupportedCurrency
	}
	out := Overview{Balance: Money{Currency: currency}, EarnedThisMonth: Money{Currency: currency}, YieldEnabled: true}

	if rate, err := s.yield.Rate(ctx, currency); err == nil {
		out.Rate = rate
	}

	acct, found, err := s.repo.FindAccount(ctx, userID, currency)
	if err != nil {
		return Overview{}, fmt.Errorf("savings: find account: %w", err)
	}
	if !found {
		return out, nil
	}
	out.Balance.AmountMinorUnits = acct.Balance
	out.YieldEnabled = acct.YieldEnabled

	if out.RecentCredits, err = s.repo.RecentCredits(ctx, acct.ID, 10); err != nil {
		return Overview{}, fmt.Errorf("savings: recent credits: %w", err)
	}
	monthStart := s.now().UTC().Format("2006-01") + "-01"
	if out.EarnedThisMonth.AmountMinorUnits, err = s.repo.EarnedSince(ctx, acct.ID, monthStart); err != nil {
		return Overview{}, fmt.Errorf("savings: earned this month: %w", err)
	}
	return out, nil
}

// MoveResult is the outcome of a Deposit or Withdraw.
type MoveResult struct {
	Status        MoveStatus
	Balance       Money
	FailureReason string
}

// Deposit moves money from Wallet into Savings.
func (s *Service) Deposit(ctx context.Context, userID, key string, amount Money) (MoveResult, error) {
	return s.move(ctx, userID, key, MoveDeposit, amount)
}

// Withdraw moves money from Savings back to Wallet.
func (s *Service) Withdraw(ctx context.Context, userID, key string, amount Money) (MoveResult, error) {
	return s.move(ctx, userID, key, MoveWithdraw, amount)
}

func (s *Service) move(ctx context.Context, userID, key string, kind MoveKind, amount Money) (MoveResult, error) {
	switch {
	case key == "":
		return MoveResult{}, ErrMissingKey
	case amount.AmountMinorUnits <= 0:
		return MoveResult{}, ErrInvalidAmount
	case !s.supports(amount.Currency):
		return MoveResult{}, ErrUnsupportedCurrency
	}

	acct, err := s.repo.EnsureAccount(ctx, userID, amount.Currency)
	if err != nil {
		return MoveResult{}, fmt.Errorf("savings: ensure account: %w", err)
	}

	m, _, err := s.repo.BeginMove(ctx, Move{
		ID: uuid.NewString(), AccountID: acct.ID, IdempotencyKey: key, Kind: kind, Amount: amount, Status: MovePending,
	})
	switch {
	case errors.Is(err, ErrInsufficientFunds):
		return MoveResult{Status: MoveFailed, Balance: Money{AmountMinorUnits: acct.Balance, Currency: amount.Currency}, FailureReason: ReasonInsufficientFunds}, nil
	case err != nil:
		return MoveResult{}, err
	}
	if m.Status != MovePending {
		return s.resultOf(ctx, userID, m)
	}

	// From here every step is idempotent under m.ID, so a retry of a
	// crashed move resumes safely.
	failReason, err := s.execute(ctx, userID, m)
	if err != nil {
		return MoveResult{}, err // leave PENDING; the caller retries with the same key
	}
	acct, err = s.repo.FinishMove(ctx, m.ID, failReason == "", failReason)
	if err != nil {
		return MoveResult{}, fmt.Errorf("savings: finish move: %w", err)
	}
	res := MoveResult{Status: MoveSettled, Balance: Money{AmountMinorUnits: acct.Balance, Currency: acct.Currency}}
	if failReason != "" {
		res.Status, res.FailureReason = MoveFailed, failReason
	}
	return res, nil
}

func (s *Service) resultOf(ctx context.Context, userID string, m Move) (MoveResult, error) {
	acct, found, err := s.repo.FindAccount(ctx, userID, m.Amount.Currency)
	if err != nil || !found {
		return MoveResult{}, fmt.Errorf("savings: reload account: %w", err)
	}
	return MoveResult{Status: m.Status, FailureReason: m.FailureReason, Balance: Money{AmountMinorUnits: acct.Balance, Currency: acct.Currency}}, nil
}

// execute runs the money-moving steps for a pending move. It returns a
// non-empty failure reason for a business failure (the move is then
// finished as FAILED with nothing left moved), or an error for an
// infrastructure failure (the move stays PENDING for a retry).
func (s *Service) execute(ctx context.Context, userID string, m Move) (string, error) {
	blocked, err := s.screener.Screen(ctx, userID, m.ID, m.Amount)
	if err != nil {
		return "", fmt.Errorf("savings: screen move: %w", err)
	}
	if blocked {
		return ReasonAccountFrozen, nil
	}

	accounts, err := s.ledgerAccounts(ctx, userID, m.Amount.Currency)
	if err != nil {
		return "", err
	}

	if m.Kind == MoveDeposit {
		err := s.post(ctx, m, "wallet-out", "savings-in", accounts.wallet, accounts.savings, s.cfg.EnforceWalletFunds)
		if errors.Is(err, ErrLedgerInsufficientFunds) {
			return ReasonInsufficientFunds, nil
		}
		if err != nil {
			return "", err
		}
		res, err := s.yield.Deposit(ctx, m.ID, m.Amount)
		if err != nil {
			return "", fmt.Errorf("savings: yield deposit: %w", err)
		}
		if !res.Settled {
			// Partner refused: undo the ledger posting so nothing is left moved.
			if err := s.post(ctx, m, "undo-savings-out", "undo-wallet-in", accounts.savings, accounts.wallet, false); err != nil {
				return "", err
			}
			return partnerReason(res.FailureReason), nil
		}
		return "", nil
	}

	// Withdraw: redeem first, so a refusal moves nothing in the ledger.
	res, err := s.yield.Redeem(ctx, m.ID, m.Amount)
	if err != nil {
		return "", fmt.Errorf("savings: yield redeem: %w", err)
	}
	if !res.Settled {
		return partnerReason(res.FailureReason), nil
	}
	if err := s.post(ctx, m, "savings-out", "wallet-in", accounts.savings, accounts.wallet, false); err != nil {
		return "", err // redeemed but not booked: stays PENDING, retry re-books idempotently
	}
	return "", nil
}

func partnerReason(r string) string {
	if r == ReasonDeclined {
		return ReasonDeclined
	}
	return ReasonPartnerDown
}

type ledgerAccountIDs struct{ wallet, savings, yieldIncome string }

// namespace makes ledger owner and transaction IDs deterministic, the
// same scheme the transfers saga uses, so a user's wallet here is the
// same ledger account the saga debits.
var namespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8") // uuid.NameSpaceURL

func deterministicUUID(name string) string {
	return uuid.NewSHA1(namespace, []byte("borderless:"+name)).String()
}

func (s *Service) ledgerAccounts(ctx context.Context, userID, currency string) (ledgerAccountIDs, error) {
	var out ledgerAccountIDs
	for _, spec := range []struct {
		dst                               *string
		ownerType, ownerName, accountType string
	}{
		{&out.wallet, "user", "user:" + userID, "wallet"},
		{&out.savings, "user", "user:" + userID, "savings"},
		{&out.yieldIncome, "internal", "internal:yield-income", "revenue"},
	} {
		id, err := s.ledger.EnsureAccount(ctx, spec.ownerType, deterministicUUID(spec.ownerName), currency, spec.accountType)
		if err != nil {
			return ledgerAccountIDs{}, fmt.Errorf("savings: ensure %s account: %w", spec.accountType, err)
		}
		*spec.dst = id
	}
	return out, nil
}

// post books one balanced pair: from loses, to gains. phase names the
// posting so retries reuse identical keys.
func (s *Service) post(ctx context.Context, m Move, fromLeg, toLeg, from, to string, guardFrom bool) error {
	entries := []LedgerEntry{
		{AccountID: from, Amount: m.Amount, Debit: true, IdempotencyKey: m.ID + ":" + fromLeg, RequireSufficientFunds: guardFrom},
		{AccountID: to, Amount: m.Amount, Debit: false, IdempotencyKey: m.ID + ":" + toLeg},
	}
	if err := s.ledger.Post(ctx, deterministicUUID("tx:savings:"+m.ID+":"+fromLeg), entries); err != nil {
		if errors.Is(err, ErrLedgerInsufficientFunds) {
			return err
		}
		return fmt.Errorf("savings: post %s: %w", fromLeg, err)
	}
	return nil
}

// SetYield turns yield on or off for the user's account.
func (s *Service) SetYield(ctx context.Context, userID, currency string, enabled bool) error {
	acct, err := s.repo.EnsureAccount(ctx, userID, currency)
	if err != nil {
		return fmt.Errorf("savings: ensure account: %w", err)
	}
	return s.repo.SetYieldEnabled(ctx, acct.ID, enabled)
}

// AccrualSummary reports one accrual run.
type AccrualSummary struct {
	Credited int
	Skipped  int // already credited for that day, or credit rounds to zero
	Failed   int
}

// AccrueDay credits one day of yield to every eligible account:
// floor(balance x annual_bps / 10000 / days_in_year). It is idempotent
// per (account, day), so it is safe to run repeatedly and to re-run
// after a crash. One account failing does not stop the others.
func (s *Service) AccrueDay(ctx context.Context, day time.Time) (AccrualSummary, error) {
	date := day.UTC().Format("2006-01-02")
	var sum AccrualSummary

	for _, currency := range s.cfg.Currencies {
		rate, err := s.yield.Rate(ctx, currency)
		if err != nil {
			return sum, fmt.Errorf("savings: rate for %s: %w", currency, err)
		}
		accts, err := s.repo.AccrualCandidates(ctx, currency)
		if err != nil {
			return sum, fmt.Errorf("savings: accrual candidates: %w", err)
		}
		for _, a := range accts {
			credit := DailyYield(a.Balance, rate.AnnualBasisPoints, s.cfg.DaysInYear)
			if credit <= 0 {
				sum.Skipped++
				continue
			}
			applied, err := s.credit(ctx, a, date, credit, rate.AnnualBasisPoints)
			switch {
			case err != nil:
				sum.Failed++
			case applied:
				sum.Credited++
			default:
				sum.Skipped++
			}
		}
	}
	return sum, nil
}

func (s *Service) credit(ctx context.Context, a Account, date string, amount int64, bps int32) (bool, error) {
	accounts, err := s.ledgerAccounts(ctx, a.UserID, a.Currency)
	if err != nil {
		return false, err
	}
	money := Money{AmountMinorUnits: amount, Currency: a.Currency}
	keyBase := "yield:" + a.ID + ":" + date
	// Book the ledger first under a per-(account, day) key; if we crash
	// before ApplyCredit, the re-run re-posts as a no-op then applies.
	err = s.ledger.Post(ctx, deterministicUUID("tx:"+keyBase), []LedgerEntry{
		{AccountID: accounts.yieldIncome, Amount: money, Debit: true, IdempotencyKey: keyBase + ":income"},
		{AccountID: accounts.savings, Amount: money, Debit: false, IdempotencyKey: keyBase + ":savings"},
	})
	if err != nil {
		return false, fmt.Errorf("savings: post yield: %w", err)
	}
	return s.repo.ApplyCredit(ctx, a.ID, date, amount, bps)
}

// DailyYield is floor(balance x annualBps / 10000 / daysInYear), computed
// with big integers so a very large balance cannot overflow.
func DailyYield(balance int64, annualBps int32, daysInYear int64) int64 {
	if balance <= 0 || annualBps <= 0 || daysInYear <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(balance), big.NewInt(int64(annualBps)))
	n.Div(n, big.NewInt(10000*daysInYear))
	return n.Int64()
}

// RecoverSummary reports one recovery run.
type RecoverSummary struct {
	Resolved     int // moves driven to settled or failed
	StillPending int // moves that hit an infrastructure error again
}

// RecoverPending resumes moves that crashed or hit an infrastructure
// error and were never retried by their caller. Each step of a move is
// idempotent under the move's ID, so resuming one is safe even if the
// caller retries at the same time (the repository finishes a move at
// most once). olderThan keeps it from racing a request still in flight.
func (s *Service) RecoverPending(ctx context.Context, olderThan time.Duration) (RecoverSummary, error) {
	var sum RecoverSummary
	pending, err := s.repo.PendingMoves(ctx, s.now().Add(-olderThan), 100)
	if err != nil {
		return sum, fmt.Errorf("savings: list pending moves: %w", err)
	}
	for _, p := range pending {
		reason, err := s.execute(ctx, p.UserID, p.Move)
		if err != nil {
			sum.StillPending++
			continue
		}
		if _, err := s.repo.FinishMove(ctx, p.ID, reason == "", reason); err != nil {
			sum.StillPending++
			continue
		}
		sum.Resolved++
	}
	return sum, nil
}

// Reconciliation compares what we owe users with what the partner holds.
type Reconciliation struct {
	Currency    string
	Owed        int64 // sum of user Savings balances
	PartnerHeld int64
	Drift       int64 // PartnerHeld - Owed
	// PendingMoves counts moves in flight. A non-zero drift while moves
	// are pending is expected; a non-zero drift with none pending is a
	// discrepancy someone must look at.
	PendingMoves int
}

// Reconcile compares total Savings balances against the partner.
func (s *Service) Reconcile(ctx context.Context, currency string) (Reconciliation, error) {
	owed, err := s.repo.TotalBalance(ctx, currency)
	if err != nil {
		return Reconciliation{}, fmt.Errorf("savings: total balance: %w", err)
	}
	held, err := s.yield.Balance(ctx, currency)
	if err != nil {
		return Reconciliation{}, fmt.Errorf("savings: partner balance: %w", err)
	}
	pending, err := s.repo.PendingMoves(ctx, s.now().Add(time.Second), 1000)
	if err != nil {
		return Reconciliation{}, fmt.Errorf("savings: list pending moves: %w", err)
	}
	return Reconciliation{Currency: currency, Owed: owed, PartnerHeld: held, Drift: held - owed, PendingMoves: len(pending)}, nil
}
