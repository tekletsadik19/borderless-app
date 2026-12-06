// Package compliance implements a rule-based check the transfer saga
// runs before releasing funds: amount thresholds and velocity limits,
// producing either an approval or a hold with a plain-language reason
// and ETA. This is not real AML/KYC — see this service's README for
// what a real vendor integration would replace.
package compliance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/borderless/backend/services/compliance/internal/limits"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// ErrHoldNotClearable is returned when the given hold ID doesn't
// exist or is not currently HELD (e.g. already cleared).
var ErrHoldNotClearable = errors.New("compliance: hold not found or not currently held")

// ErrHoldUnderScreeningReview is returned when a hold was raised by a
// sanctions screening case that has not been resolved as a false
// positive: the case must be reviewed first.
var ErrHoldUnderScreeningReview = errors.New("compliance: hold is linked to an unresolved screening case")

// AmountThresholdMinorUnits is the single-transfer amount (in the
// transfer's own currency's minor units) above which a transfer is
// held for review, regardless of the sender's history.
const AmountThresholdMinorUnits = 100_000 // 1,000.00 in a 2-decimal currency

// VelocityWindow is the rolling window velocity limits are evaluated
// over.
const VelocityWindow = 24 * time.Hour

// VelocityMaxCount is the number of transfers a sender may make within
// VelocityWindow before additional transfers are held.
const VelocityMaxCount = 3

// VelocityMaxTotalMinorUnits is the cumulative amount a sender may
// send within VelocityWindow before additional transfers are held.
const VelocityMaxTotalMinorUnits = 150_000 // 1,500.00

// ReviewWindow is the best-effort ETA communicated to the sender for
// how long a hold takes to clear — a fixed estimate for this rule-based
// stub, not a prediction from real case data.
const ReviewWindow = 2 * time.Hour

// Outcome is the result of a compliance check.
type Outcome string

// Outcome values.
const (
	OutcomeApproved Outcome = "APPROVED"
	OutcomeHeld     Outcome = "HELD"
	// OutcomeRefused: the transfer may not go ahead as it stands (see
	// CheckResult.RefusalCode); nothing is held for review.
	OutcomeRefused Outcome = "REFUSED"
)

// Money is an amount in minor units (e.g. cents), never a float.
type Money struct {
	AmountMinorUnits int64
	Currency         string
}

// CheckResult is what CheckTransfer returns.
type CheckResult struct {
	Outcome             Outcome
	HoldID              string // set only when Outcome == OutcomeHeld
	PlainLanguageReason string
	EstimatedClearBy    time.Time // zero when Outcome == OutcomeApproved
	RefusalCode         string    // set only when Outcome == OutcomeRefused
}

// Hold is a persisted held transfer, from creation through clearing.
type Hold struct {
	ID               string
	TransferID       string
	UserID           string
	Outcome          Outcome // HELD, or APPROVED once cleared
	Reason           string
	CreatedAt        time.Time
	EstimatedClearBy time.Time
	ClearedAt        *time.Time
	ClearedBy        string
	// ScreeningCaseIDs are the sanctions screening cases that caused the
	// hold; it cannot be cleared until each is resolved as a false
	// positive.
	ScreeningCaseIDs []string
}

// Beneficiary is the third party a payout goes to: the saved recipient's
// ID and the name the payout partner has on record. Zero for moves
// without one (savings).
type Beneficiary struct {
	RecipientID string
	Name        string
	// Account is the payout account, "<partner>:<account_ref>". Set for a
	// payout to a third party, which makes the transfer subject to the
	// Transfer of Funds Regulation (see Travel).
	Account string
}

// PartyCheck is the screening verdict on a transfer's parties.
type PartyCheck struct {
	Hold bool
	// Reason is plain language for the sender. It never says "sanctions":
	// telling someone they matched a list is tipping off.
	Reason string
	// CaseIDs are the screening cases behind the hold, if any.
	CaseIDs []string
	// ReviewWindow is the ETA to show; the ReviewWindow constant if zero.
	ReviewWindow time.Duration
}

// PartyGate screens a transfer's sender and beneficiary (sanctions
// screening, internal/screening). It must fail closed: anything it cannot
// establish is a hold or an error, never a pass.
type PartyGate interface {
	CheckParties(ctx context.Context, transferID, senderID string, b Beneficiary) (PartyCheck, error)
}

// TravelRecorder records the payer and payee information a payout to a
// third party must carry (EU TFR 2023/1113). It returns a *travel.Refusal
// as the error when the information the transfer's band needs is not
// complete.
type TravelRecorder interface {
	Make(ctx context.Context, transferID, userID string, amountMinor int64, currency string, payee travel.Payee) (travel.Record, error)
}

// LimitGate applies the sender's account-tier and payout-partner limits. It
// returns an error when it cannot decide, which refuses nothing and approves
// nothing: the check fails.
type LimitGate interface {
	Check(ctx context.Context, transferID, userID string, amountMinor int64, currency, payee string) (limits.Verdict, error)
}

// Monitor is transaction monitoring: it records the transfer, runs the rules
// and opens a case when one asks for review. An error means it could not
// decide; the check then fails rather than approving.
type Monitor interface {
	Assess(ctx context.Context, t monitoring.Transfer) (monitoring.Assessment, error)
}

// AccountGate says whether an account is closed or being erased, so it must
// not send money.
type AccountGate interface {
	Restricted(ctx context.Context, userID string) (bool, error)
}

// Stats summarizes a sender's recent transfer activity for velocity
// checks.
type Stats struct {
	Count           int
	TotalMinorUnits int64
}

// Store is the persistence boundary. The Postgres implementation
// lives in this service's internal/postgres package.
type Store interface {
	// RecordCheck logs every CheckTransfer call (approved or held) so
	// future velocity checks can see it — including approved ones,
	// since velocity is about total activity, not just past holds.
	RecordCheck(ctx context.Context, transferID, userID string, amount Money, outcome Outcome) error

	// RecentStats returns the sender's transfer count and total amount
	// since the given time.
	RecentStats(ctx context.Context, userID string, since time.Time) (Stats, error)

	CreateHold(ctx context.Context, h Hold) error
	GetHold(ctx context.Context, id string) (Hold, bool, error)

	// ClearHold marks a hold approved, but only if it is currently
	// HELD — implementations must make this check atomic (a single
	// conditional UPDATE), not a read-then-write, so a hold can't be
	// cleared twice or cleared after being cleared already. A hold with
	// a screening case not resolved as a false positive is
	// ErrHoldUnderScreeningReview.
	ClearHold(ctx context.Context, id, clearedBy string, clearedAt time.Time) (Hold, error)

	// OpenHolds returns holds with no decision yet, oldest first,
	// optionally for one sender only (userID "" for all).
	OpenHolds(ctx context.Context, userID string, limit int) ([]Hold, error)
}

// IDGenerator produces a fresh hold ID.
type IDGenerator func() string

// Service evaluates and manages compliance checks.
type Service struct {
	Store Store
	NewID IDGenerator
	Now   func() time.Time
	// Parties screens the sender and beneficiary before the amount and
	// velocity rules run. Optional: nil skips screening.
	Parties PartyGate
	// Travel records the payer and payee information of a payout before
	// anything else runs: a transfer without the information its band
	// needs is refused, not reviewed. Nil disables the TFR gate (only for
	// tests and deployments with no payouts); production wires it.
	Travel TravelRecorder
	// Limits refuses a transfer over the sender's tier limits or the payout
	// partner's cap, before screening and before any money moves. Nil
	// disables limits (tests only; production wires it).
	Limits LimitGate
	// Monitor holds a transfer for review when a monitoring rule fires or the
	// customer risk score is high. Nil disables it (tests only).
	Monitor Monitor
	// Accounts refuses a transfer from a closed or being-erased account.
	Accounts AccountGate
}

// New returns a Service.
func New(store Store, newID IDGenerator, now func() time.Time) *Service {
	return &Service{Store: store, NewID: newID, Now: now}
}

// CheckTransfer evaluates the transfer against the amount-threshold
// and velocity rules, records the check for future velocity
// evaluation, and — if held — creates a Hold row.
func (s *Service) CheckTransfer(ctx context.Context, transferID, userID string, amount Money) (CheckResult, error) {
	return s.CheckTransferTo(ctx, transferID, userID, amount, Beneficiary{})
}

// CheckTransferTo is CheckTransfer for a payout to a beneficiary: the
// sender and beneficiary are screened first (Parties), and a screening
// hold wins over the amount and velocity rules.
func (s *Service) CheckTransferTo(ctx context.Context, transferID, userID string, amount Money, b Beneficiary) (CheckResult, error) {
	now := s.Now()

	if s.Accounts != nil {
		closed, err := s.Accounts.Restricted(ctx, userID)
		if err != nil {
			return CheckResult{}, fmt.Errorf("compliance: account status: %w", err)
		}
		if closed {
			return CheckResult{Outcome: OutcomeRefused, RefusalCode: "ACCOUNT_CLOSED", PlainLanguageReason: "This account is closed, so it can't send money."}, nil
		}
	}

	if s.Travel != nil && b.Account != "" {
		if _, err := s.Travel.Make(ctx, transferID, userID, amount.AmountMinorUnits, amount.Currency, travel.Payee{Name: b.Name, Account: b.Account}); err != nil {
			var refusal *travel.Refusal
			if errors.As(err, &refusal) {
				return CheckResult{Outcome: OutcomeRefused, RefusalCode: refusal.Code, PlainLanguageReason: refusal.Reason}, nil
			}
			return CheckResult{}, fmt.Errorf("compliance: travel information: %w", err)
		}
	}

	if s.Limits != nil {
		v, err := s.Limits.Check(ctx, transferID, userID, amount.AmountMinorUnits, amount.Currency, b.Account)
		if err != nil {
			return CheckResult{}, fmt.Errorf("compliance: limits: %w", err)
		}
		if !v.Allowed {
			return CheckResult{Outcome: OutcomeRefused, RefusalCode: v.Code, PlainLanguageReason: v.Reason}, nil
		}
	}

	if s.Parties != nil {
		pc, err := s.Parties.CheckParties(ctx, transferID, userID, b)
		if err != nil {
			return CheckResult{}, fmt.Errorf("compliance: screen parties: %w", err)
		}
		if pc.Hold {
			window := pc.ReviewWindow
			if window <= 0 {
				window = ReviewWindow
			}
			return s.hold(ctx, now, transferID, userID, amount, pc.Reason, window, pc.CaseIDs)
		}
	}

	if s.Monitor != nil {
		a, err := s.Monitor.Assess(ctx, monitoring.Transfer{ID: transferID, UserID: userID, AmountMinor: amount.AmountMinorUnits, Currency: amount.Currency, Payee: b.Account})
		if err != nil {
			return CheckResult{}, fmt.Errorf("compliance: monitoring: %w", err)
		}
		if a.Hold {
			return s.hold(ctx, now, transferID, userID, amount, monitoring.Reason, ReviewWindow, nil)
		}
	}

	stats, err := s.Store.RecentStats(ctx, userID, now.Add(-VelocityWindow))
	if err != nil {
		return CheckResult{}, fmt.Errorf("compliance: get recent stats: %w", err)
	}

	outcome, reason := evaluate(amount, stats)
	if outcome == OutcomeHeld {
		return s.hold(ctx, now, transferID, userID, amount, reason, ReviewWindow, nil)
	}

	if err := s.Store.RecordCheck(ctx, transferID, userID, amount, outcome); err != nil {
		return CheckResult{}, fmt.Errorf("compliance: record check: %w", err)
	}
	return CheckResult{Outcome: OutcomeApproved}, nil
}

// hold records a held check and creates its Hold row.
func (s *Service) hold(ctx context.Context, now time.Time, transferID, userID string, amount Money, reason string, window time.Duration, caseIDs []string) (CheckResult, error) {
	if err := s.Store.RecordCheck(ctx, transferID, userID, amount, OutcomeHeld); err != nil {
		return CheckResult{}, fmt.Errorf("compliance: record check: %w", err)
	}

	clearBy := now.Add(window)
	hold := Hold{
		ID:               s.NewID(),
		TransferID:       transferID,
		UserID:           userID,
		Outcome:          OutcomeHeld,
		Reason:           reason,
		CreatedAt:        now,
		EstimatedClearBy: clearBy,
		ScreeningCaseIDs: caseIDs,
	}
	if err := s.Store.CreateHold(ctx, hold); err != nil {
		return CheckResult{}, fmt.Errorf("compliance: create hold: %w", err)
	}

	return CheckResult{
		Outcome:             OutcomeHeld,
		HoldID:              hold.ID,
		PlainLanguageReason: reason,
		EstimatedClearBy:    clearBy,
	}, nil
}

// ClearHold releases a held transfer.
func (s *Service) ClearHold(ctx context.Context, holdID, clearedBy string) (Hold, error) {
	h, err := s.Store.ClearHold(ctx, holdID, clearedBy, s.Now())
	if err != nil {
		return Hold{}, fmt.Errorf("compliance: clear hold: %w", err)
	}
	return h, nil
}

// GetHoldStatus reads back a hold's current state.
func (s *Service) GetHoldStatus(ctx context.Context, holdID string) (Hold, bool, error) {
	h, found, err := s.Store.GetHold(ctx, holdID)
	if err != nil {
		return Hold{}, false, fmt.Errorf("compliance: get hold: %w", err)
	}
	return h, found, nil
}

// evaluate applies the amount-threshold and velocity rules, in order,
// returning the first one that trips (each rule has a distinct,
// plain-language reason — the sender should know *why* a transfer was
// held, not just that it was).
func evaluate(amount Money, stats Stats) (Outcome, string) {
	if amount.AmountMinorUnits > AmountThresholdMinorUnits {
		return OutcomeHeld, "This transfer is larger than usual, so we're doing a quick review before it goes through."
	}
	if stats.Count+1 > VelocityMaxCount {
		return OutcomeHeld, "You've sent several transfers recently, so we're doing a quick review before this one goes through."
	}
	if stats.TotalMinorUnits+amount.AmountMinorUnits > VelocityMaxTotalMinorUnits {
		return OutcomeHeld, "Your total transfers today are higher than usual, so we're doing a quick review before this one goes through."
	}
	return OutcomeApproved, ""
}

// MaxOpenHolds bounds one page of the review queue.
const MaxOpenHolds = 500

// ListOpenHolds returns the review queue: holds still waiting for a
// decision, oldest first. limit <= 0 means 100.
func (s *Service) ListOpenHolds(ctx context.Context, userID string, limit int) ([]Hold, error) {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, MaxOpenHolds)
	holds, err := s.Store.OpenHolds(ctx, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("compliance: list open holds: %w", err)
	}
	return holds, nil
}
