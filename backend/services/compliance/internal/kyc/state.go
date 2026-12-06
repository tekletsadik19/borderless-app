// Package kyc owns each user's identity-verification (KYC) state: the
// state machine, its append-only history, and the flow the app drives
// (start, upload, submit, read status). The vendor (Sumsub, simulated by
// default) is reached only through partner-adapters, behind
// adapters.IdentityVerificationPort.
package kyc

import "github.com/borderless/backend/libs/adapters"

// State is a user's place in the verification state machine.
type State string

// States. NotStarted is never stored: it is the state of a user with no
// history.
const (
	NotStarted    State = "NOT_STARTED"
	Pending       State = "PENDING"
	Verified      State = "VERIFIED"
	RetryRequired State = "RETRY_REQUIRED"
	Rejected      State = "REJECTED"
	ManualReview  State = "MANUAL_REVIEW"
)

// allowed lists every transition the state machine accepts:
//
//	NOT_STARTED    -> PENDING                               (the user starts)
//	PENDING        -> VERIFIED | RETRY_REQUIRED | REJECTED | MANUAL_REVIEW
//	RETRY_REQUIRED -> PENDING (the user tries again) | any decision
//	MANUAL_REVIEW  -> VERIFIED | RETRY_REQUIRED | REJECTED  (a person decided)
//	VERIFIED       -> PENDING (re-verification after a profile change)
//	                | MANUAL_REVIEW | RETRY_REQUIRED | REJECTED (the vendor
//	                  revised its decision, e.g. ongoing monitoring)
//	REJECTED       -> nothing: final. Only an operator could reopen it, and
//	                  that tool does not exist yet.
var allowed = map[State][]State{
	NotStarted:    {Pending},
	Pending:       {Verified, RetryRequired, Rejected, ManualReview},
	RetryRequired: {Pending, Verified, Rejected, ManualReview},
	ManualReview:  {Verified, RetryRequired, Rejected},
	Verified:      {Pending, ManualReview, RetryRequired, Rejected},
	Rejected:      nil,
}

// Allowed reports whether the state machine accepts from -> to.
func Allowed(from, to State) bool {
	for _, s := range allowed[from] {
		if s == to {
			return true
		}
	}
	return false
}

// target is the state a vendor review points to. INIT (nothing submitted)
// points nowhere.
func target(r adapters.ReviewStatus) (State, bool) {
	switch r {
	case adapters.ReviewPending:
		return Pending, true
	case adapters.ReviewApproved:
		return Verified, true
	case adapters.ReviewRetry:
		return RetryRequired, true
	case adapters.ReviewRejected:
		return Rejected, true
	case adapters.ReviewOnHold:
		return ManualReview, true
	default:
		return "", false
	}
}

// Next applies a vendor review to the current state. changed is false
// when the review leaves the state as it is: it already is the state the
// review points to (a duplicate), the review points nowhere, or the
// transition is not allowed (e.g. anything after a final rejection).
func Next(from State, review adapters.ReviewStatus) (to State, changed bool) {
	t, ok := target(review)
	if !ok || t == from || !Allowed(from, t) {
		return from, false
	}
	return t, true
}

// CanStart reports whether the user may (re)start verification from s.
// Starting again while PENDING is also accepted, so an interrupted flow
// can resume, but it is not advertised.
func CanStart(s State) bool {
	return s == NotStarted || s == RetryRequired || s == Verified
}

func startable(s State) bool {
	return CanStart(s) || s == Pending
}
