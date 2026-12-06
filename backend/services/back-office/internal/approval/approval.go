// Package approval is maker-checker (four eyes): the rules for who may
// ask for a risky action, who may decide it, and what state a request is
// in. It has no I/O; internal/postgres stores requests and decisions
// append-only and internal/server carries approved actions out.
//
// Lifecycle:
//
//	PENDING --approve (checker != maker)--> APPROVED --execute--> executed
//	        --reject  (checker != maker)--> REJECTED
//	        --withdraw (the maker)--------> WITHDRAWN
//	        --nobody before expiry--------> EXPIRED
//
// A request is decided at most once (the first decision wins, enforced by
// the database), and only while it has not expired.
package approval

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/borderless/backend/services/back-office/internal/rbac"
)

// Kind is what an approval would do.
type Kind string

// The kinds of action that need two people.
const (
	RefundTransfer   Kind = "REFUND_TRANSFER"
	ReleaseHold      Kind = "RELEASE_HOLD"
	UnfreezeAccount  Kind = "UNFREEZE_ACCOUNT"
	LedgerAdjustment Kind = "LEDGER_ADJUSTMENT"
	// LimitTierChange moves a sender to another limit tier (STANDARD or
	// ENHANCED): a limit override.
	LimitTierChange Kind = "LIMIT_TIER_CHANGE"
)

// Rule is who may make and who may check one kind.
type Rule struct {
	Makers   []rbac.Role
	Checkers []rbac.Role
	// RecordedOnly: approving it records the decision and executes
	// nothing (the ledger has no reviewed adjustment API yet).
	RecordedOnly bool
}

// Policy is the maker-checker rule per kind.
var Policy = map[Kind]Rule{
	RefundTransfer: {
		Makers:   []rbac.Role{rbac.Support, rbac.Finance, rbac.Admin},
		Checkers: []rbac.Role{rbac.Finance, rbac.Admin},
	},
	ReleaseHold: {
		Makers:   []rbac.Role{rbac.Compliance, rbac.Admin},
		Checkers: []rbac.Role{rbac.Compliance, rbac.Admin},
	},
	UnfreezeAccount: {
		Makers:   []rbac.Role{rbac.Support, rbac.Compliance, rbac.Admin},
		Checkers: []rbac.Role{rbac.Compliance, rbac.Admin},
	},
	LimitTierChange: {
		Makers:   []rbac.Role{rbac.Compliance, rbac.Admin},
		Checkers: []rbac.Role{rbac.Compliance, rbac.Admin},
	},
	LedgerAdjustment: {
		Makers:       []rbac.Role{rbac.Finance, rbac.Admin},
		Checkers:     []rbac.Role{rbac.Finance, rbac.Admin},
		RecordedOnly: true,
	},
}

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { _, ok := Policy[k]; return ok }

// Status is where a request is.
type Status string

// The statuses. Only PENDING can change.
const (
	Pending   Status = "PENDING"
	Approved  Status = "APPROVED"
	Rejected  Status = "REJECTED"
	Withdrawn Status = "WITHDRAWN"
	Expired   Status = "EXPIRED"
)

// Outcome is a decision. Expiry is not a decision: it is the absence of
// one by the deadline.
type Outcome string

// The decisions.
const (
	OutcomeApproved  Outcome = "APPROVED"
	OutcomeRejected  Outcome = "REJECTED"
	OutcomeWithdrawn Outcome = "WITHDRAWN"
)

// Errors. Each maps to one gRPC status in internal/server.
var (
	ErrNotPermitted    = errors.New("approval: your roles do not allow this for this kind of action")
	ErrSelfApproval    = errors.New("approval: the maker cannot decide their own request")
	ErrNotMaker        = errors.New("approval: only the maker can withdraw a request")
	ErrNotPending      = errors.New("approval: the request is no longer pending")
	ErrExpired         = errors.New("approval: the request has expired")
	ErrNotApproved     = errors.New("approval: the request is not approved")
	ErrAlreadyExecuted = errors.New("approval: the action has already been carried out")
	ErrInvalid         = errors.New("approval: invalid request")
)

// MaxReason bounds every free-text reason (the audit log's own limit).
const MaxReason = 2000

// Request is what a maker asked for. Params are the action's arguments,
// as stored (see Params*).
type Request struct {
	ID         string
	Kind       Kind
	Params     Params
	Reason     string
	Maker      string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	TargetType string
	TargetID   string
}

// Decision is the one decision a request gets.
type Decision struct {
	RequestID string
	Outcome   Outcome
	Checker   string
	Reason    string
	DecidedAt time.Time
}

// ExecutionOutcome is how one attempt to carry out an approved action
// ended.
type ExecutionOutcome string

// Execution outcomes.
const (
	ExecSucceeded ExecutionOutcome = "SUCCEEDED"
	ExecFailed    ExecutionOutcome = "FAILED"
)

// Execution is one attempt to carry out an approved request.
type Execution struct {
	ID         string
	RequestID  string
	Outcome    ExecutionOutcome
	Detail     string
	ExecutedBy string
	ExecutedAt time.Time
}

// State is a request with its decision and latest execution attempt.
type State struct {
	Request
	Decision      *Decision
	LastExecution *Execution
	// Succeeded is true once any execution attempt succeeded.
	Succeeded bool
}

// Status is the request's status at now.
func (s State) Status(now time.Time) Status {
	if s.Decision != nil {
		switch s.Decision.Outcome {
		case OutcomeApproved:
			return Approved
		case OutcomeRejected:
			return Rejected
		case OutcomeWithdrawn:
			return Withdrawn
		}
	}
	if !now.Before(s.ExpiresAt) {
		return Expired
	}
	return Pending
}

// Params are an action's arguments. Exactly the fields its kind needs are
// set; Validate checks that.
type Params struct {
	UserID     string `json:"user_id,omitempty"`
	TransferID string `json:"transfer_id,omitempty"`
	HoldID     string `json:"hold_id,omitempty"`
	// Ledger adjustment.
	OwnerType   string `json:"owner_type,omitempty"`
	OwnerID     string `json:"owner_id,omitempty"`
	AccountType string `json:"account_type,omitempty"`
	AmountMinor int64  `json:"amount_minor,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Direction   string `json:"direction,omitempty"` // "DEBIT" or "CREDIT"
	// Tier is the limit tier a LimitTierChange moves the sender to.
	Tier string `json:"tier,omitempty"`
}

// NewRequest validates what a maker asks for and builds the request:
// the maker must hold a role allowed to make this kind, give a reason,
// and name a well-formed target. The request expires after ttl.
func NewRequest(id string, kind Kind, p Params, reason, maker string, makerRoles []rbac.Role, now time.Time, ttl time.Duration) (Request, error) {
	rule, ok := Policy[kind]
	if !ok {
		return Request{}, fmt.Errorf("%w: unknown kind", ErrInvalid)
	}
	if !anyOf(makerRoles, rule.Makers) {
		return Request{}, ErrNotPermitted
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return Request{}, fmt.Errorf("%w: a reason (up to %d characters) is required", ErrInvalid, MaxReason)
	}
	if strings.TrimSpace(maker) == "" {
		return Request{}, fmt.Errorf("%w: no maker", ErrInvalid)
	}
	if ttl <= 0 {
		return Request{}, fmt.Errorf("%w: expiry must be positive", ErrInvalid)
	}
	targetType, targetID, err := validate(kind, p)
	if err != nil {
		return Request{}, err
	}
	return Request{
		ID: id, Kind: kind, Params: p, Reason: reason, Maker: maker,
		CreatedAt: now, ExpiresAt: now.Add(ttl), TargetType: targetType, TargetID: targetID,
	}, nil
}

// Decide checks that checker may decide s now with the given outcome,
// and returns the decision.
func Decide(s State, outcome Outcome, checker string, checkerRoles []rbac.Role, reason string, now time.Time) (Decision, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > MaxReason {
		return Decision{}, fmt.Errorf("%w: reason is longer than %d characters", ErrInvalid, MaxReason)
	}
	switch outcome {
	case OutcomeApproved, OutcomeRejected:
		if sameStaff(checker, s.Maker) {
			return Decision{}, ErrSelfApproval
		}
		if !anyOf(checkerRoles, Policy[s.Kind].Checkers) {
			return Decision{}, ErrNotPermitted
		}
		if outcome == OutcomeRejected && reason == "" {
			return Decision{}, fmt.Errorf("%w: a rejection needs a reason", ErrInvalid)
		}
	case OutcomeWithdrawn:
		if !sameStaff(checker, s.Maker) {
			return Decision{}, ErrNotMaker
		}
	default:
		return Decision{}, fmt.Errorf("%w: unknown outcome", ErrInvalid)
	}
	switch s.Status(now) {
	case Pending:
	case Expired:
		return Decision{}, ErrExpired
	default:
		return Decision{}, ErrNotPending
	}
	return Decision{RequestID: s.ID, Outcome: outcome, Checker: checker, Reason: reason, DecidedAt: now}, nil
}

// CanRetry checks that who may carry out an approved request again: it
// is approved, not yet carried out, executable, and who is a permitted
// checker other than the maker (the maker never triggers their own
// action, not even a retry).
func CanRetry(s State, who string, roles []rbac.Role, now time.Time) error {
	if s.Status(now) != Approved {
		return ErrNotApproved
	}
	if Policy[s.Kind].RecordedOnly {
		return fmt.Errorf("%w: nothing to execute for this kind", ErrInvalid)
	}
	if s.Succeeded {
		return ErrAlreadyExecuted
	}
	if sameStaff(who, s.Maker) {
		return ErrSelfApproval
	}
	if !anyOf(roles, Policy[s.Kind].Checkers) {
		return ErrNotPermitted
	}
	return nil
}

// AuditAction is the audit code for verb ("requested", "approved",
// "rejected", "withdrawn", "executed", "execution_retried") on kind.
func AuditAction(kind Kind, verb string) string {
	prefix := map[Kind]string{
		RefundTransfer:   "backoffice.transfer.refund",
		ReleaseHold:      "backoffice.compliance_hold.release",
		UnfreezeAccount:  "backoffice.account.unfreeze",
		LedgerAdjustment: "backoffice.ledger.adjustment",
		LimitTierChange:  "backoffice.account.tier_change",
	}[kind]
	return prefix + "." + verb
}

func validate(kind Kind, p Params) (targetType, targetID string, err error) {
	bad := func(msg string) (string, string, error) { return "", "", fmt.Errorf("%w: %s", ErrInvalid, msg) }
	only := func(set ...string) bool {
		fields := map[string]bool{
			"user_id": p.UserID != "", "transfer_id": p.TransferID != "", "hold_id": p.HoldID != "",
			"owner_type": p.OwnerType != "", "owner_id": p.OwnerID != "", "account_type": p.AccountType != "",
			"amount": p.AmountMinor != 0, "currency": p.Currency != "", "direction": p.Direction != "",
			"tier": p.Tier != "",
		}
		for f, isSet := range fields {
			if isSet != slices.Contains(set, f) {
				return false
			}
		}
		return true
	}
	for _, v := range []string{p.UserID, p.TransferID, p.HoldID, p.OwnerType, p.OwnerID, p.AccountType, p.Currency, p.Direction, p.Tier} {
		if len(v) > 256 || strings.TrimSpace(v) != v {
			return bad("identifiers must be at most 256 characters, without surrounding spaces")
		}
	}
	switch kind {
	case RefundTransfer:
		if !only("user_id", "transfer_id") {
			return bad("a refund names the sender's user_id and the transfer_id")
		}
		return "transfer", p.TransferID, nil
	case ReleaseHold:
		if !only("hold_id") {
			return bad("a hold release names the hold_id")
		}
		return "compliance_hold", p.HoldID, nil
	case UnfreezeAccount:
		if !only("user_id") {
			return bad("an unfreeze names the user_id")
		}
		return "account", p.UserID, nil
	case LimitTierChange:
		if !only("user_id", "tier") {
			return bad("a tier change names the user_id and the tier")
		}
		if p.Tier != "STANDARD" && p.Tier != "ENHANCED" {
			return bad("tier must be STANDARD or ENHANCED")
		}
		return "account", p.UserID, nil
	case LedgerAdjustment:
		if !only("owner_type", "owner_id", "account_type", "amount", "currency", "direction") {
			return bad("an adjustment names the ledger account (owner_type, owner_id, account_type), amount, currency and direction")
		}
		if p.AmountMinor <= 0 {
			return bad("the amount must be positive; the direction says which way")
		}
		if len(p.Currency) != 3 || strings.ToUpper(p.Currency) != p.Currency {
			return bad("currency must be an ISO 4217 code such as EUR")
		}
		if p.Direction != "DEBIT" && p.Direction != "CREDIT" {
			return bad("direction must be DEBIT or CREDIT")
		}
		return "ledger_account", p.OwnerType + ":" + p.OwnerID + ":" + p.AccountType + ":" + p.Currency, nil
	}
	return bad("unknown kind")
}

func anyOf(have, allowed []rbac.Role) bool {
	for _, r := range have {
		if slices.Contains(allowed, r) {
			return true
		}
	}
	return false
}

func sameStaff(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
