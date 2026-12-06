package clients

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/borderless/backend/services/scheduler/internal/plan"
)

func TestClassify(t *testing.T) {
	cases := map[string]struct {
		err    error
		refuse bool
		reason string
	}{
		"funds":     {status.Error(codes.FailedPrecondition, "insufficient funds"), true, "there was not enough money in your wallet"},
		"recipient": {status.Error(codes.FailedPrecondition, "recipient_not_found"), true, "the recipient is no longer available"},
		"limit":     {status.Error(codes.FailedPrecondition, "LIMIT_DAILY"), true, "it would go over your sending limit"},
		"other":     {status.Error(codes.InvalidArgument, "weird"), true, "it could not be completed"},
		"down":      {status.Error(codes.Unavailable, "connection refused"), false, ""},
		"timeout":   {status.Error(codes.DeadlineExceeded, "slow"), false, ""},
	}
	for name, c := range cases {
		var r plan.ErrRefused
		got := errors.As(classify(c.err), &r)
		if got != c.refuse || r.Reason != c.reason {
			t.Errorf("%s: refused=%v reason=%q", name, got, r.Reason)
		}
	}
}
