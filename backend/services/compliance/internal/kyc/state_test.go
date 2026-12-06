package kyc

import (
	"testing"

	"github.com/borderless/backend/libs/adapters"
)

func TestNext_ReviewMapping(t *testing.T) {
	tests := []struct {
		from    State
		review  adapters.ReviewStatus
		to      State
		changed bool
	}{
		// The issue's mapping, from PENDING.
		{Pending, adapters.ReviewApproved, Verified, true},        // GREEN
		{Pending, adapters.ReviewRetry, RetryRequired, true},      // RED + RETRY
		{Pending, adapters.ReviewRejected, Rejected, true},        // RED + FINAL
		{Pending, adapters.ReviewOnHold, ManualReview, true},      // applicantOnHold
		{Pending, adapters.ReviewPending, Pending, false},         // still waiting
		{Pending, adapters.ReviewInit, Pending, false},            // nothing submitted
		{Pending, adapters.ReviewStatus("BOGUS"), Pending, false}, // unknown: ignored
		// Duplicates change nothing.
		{Verified, adapters.ReviewApproved, Verified, false},
		{Rejected, adapters.ReviewRejected, Rejected, false},
		// A final rejection is final.
		{Rejected, adapters.ReviewApproved, Rejected, false},
		{Rejected, adapters.ReviewPending, Rejected, false},
		// Manual review ends in a decision, never back in the queue.
		{ManualReview, adapters.ReviewApproved, Verified, true},
		{ManualReview, adapters.ReviewRetry, RetryRequired, true},
		{ManualReview, adapters.ReviewPending, ManualReview, false},
		// After RETRY the user resubmits.
		{RetryRequired, adapters.ReviewPending, Pending, true},
		{RetryRequired, adapters.ReviewApproved, Verified, true},
		// The vendor can revise an approval.
		{Verified, adapters.ReviewOnHold, ManualReview, true},
		{Verified, adapters.ReviewRejected, Rejected, true},
		// No decision without having started.
		{NotStarted, adapters.ReviewApproved, NotStarted, false},
		{NotStarted, adapters.ReviewPending, Pending, true},
	}
	for _, tt := range tests {
		to, changed := Next(tt.from, tt.review)
		if to != tt.to || changed != tt.changed {
			t.Errorf("Next(%s, %s) = %s, %v; want %s, %v", tt.from, tt.review, to, changed, tt.to, tt.changed)
		}
	}
}

func TestAllowed_NothingLeavesRejectedAndNothingReturnsToNotStarted(t *testing.T) {
	all := []State{NotStarted, Pending, Verified, RetryRequired, Rejected, ManualReview}
	for _, to := range all {
		if Allowed(Rejected, to) {
			t.Errorf("REJECTED -> %s allowed", to)
		}
		if Allowed(to, NotStarted) {
			t.Errorf("%s -> NOT_STARTED allowed", to)
		}
		if Allowed(to, to) {
			t.Errorf("%s -> itself allowed", to)
		}
	}
}

func TestCanStart(t *testing.T) {
	for s, want := range map[State]bool{NotStarted: true, RetryRequired: true, Verified: true, Pending: false, Rejected: false, ManualReview: false} {
		if CanStart(s) != want {
			t.Errorf("CanStart(%s) = %v", s, !want)
		}
	}
	if !startable(Pending) || startable(Rejected) || startable(ManualReview) {
		t.Error("startable: resuming while PENDING must work; REJECTED and MANUAL_REVIEW must not")
	}
}
