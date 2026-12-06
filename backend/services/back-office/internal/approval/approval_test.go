package approval

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/borderless/backend/services/back-office/internal/rbac"
)

var t0 = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

func roles(r ...rbac.Role) []rbac.Role { return r }

func refund(t *testing.T) State {
	t.Helper()
	req, err := NewRequest("req-1", RefundTransfer, Params{UserID: "u1", TransferID: "t1"}, "customer reported duplicate", "maker@b.example", roles(rbac.Support), t0, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return State{Request: req}
}

func TestNewRequest_MakerPermissions(t *testing.T) {
	params := map[Kind]Params{
		RefundTransfer:   {UserID: "u", TransferID: "t"},
		ReleaseHold:      {HoldID: "h"},
		UnfreezeAccount:  {UserID: "u"},
		LedgerAdjustment: {OwnerType: "user", OwnerID: "u", AccountType: "wallet", AmountMinor: 100, Currency: "EUR", Direction: "CREDIT"},
	}
	// kind -> roles that may make it.
	matrix := map[Kind][]rbac.Role{
		RefundTransfer:   {rbac.Support, rbac.Finance, rbac.Admin},
		ReleaseHold:      {rbac.Compliance, rbac.Admin},
		UnfreezeAccount:  {rbac.Support, rbac.Compliance, rbac.Admin},
		LedgerAdjustment: {rbac.Finance, rbac.Admin},
	}
	for kind, allowed := range matrix {
		for _, r := range rbac.AllRoles {
			_, err := NewRequest("id", kind, params[kind], "why", "m@b.example", roles(r), t0, time.Hour)
			want := false
			for _, a := range allowed {
				want = want || a == r
			}
			if (err == nil) != want {
				t.Errorf("make %s as %s: err=%v, want allowed=%v", kind, r, err, want)
			}
			if err != nil && !errors.Is(err, ErrNotPermitted) {
				t.Errorf("make %s as %s: %v is not ErrNotPermitted", kind, r, err)
			}
		}
		if _, err := NewRequest("id", kind, params[kind], "why", "m@b.example", nil, t0, time.Hour); !errors.Is(err, ErrNotPermitted) {
			t.Errorf("make %s with no role: %v", kind, err)
		}
	}
}

func TestDecide_CheckerPermissions(t *testing.T) {
	matrix := map[Kind][]rbac.Role{
		RefundTransfer:   {rbac.Finance, rbac.Admin},
		ReleaseHold:      {rbac.Compliance, rbac.Admin},
		UnfreezeAccount:  {rbac.Compliance, rbac.Admin},
		LedgerAdjustment: {rbac.Finance, rbac.Admin},
	}
	for kind, allowed := range matrix {
		s := State{Request: Request{ID: "r", Kind: kind, Maker: "maker@b.example", ExpiresAt: t0.Add(time.Hour)}}
		for _, r := range rbac.AllRoles {
			_, err := Decide(s, OutcomeApproved, "checker@b.example", roles(r), "", t0)
			want := false
			for _, a := range allowed {
				want = want || a == r
			}
			if (err == nil) != want {
				t.Errorf("approve %s as %s: err=%v, want allowed=%v", kind, r, err, want)
			}
		}
	}
}

// The core four-eyes guarantee: the same person can never be both.
func TestDecide_MakerCannotApproveOrRejectOwnRequest(t *testing.T) {
	s := refund(t)
	for _, outcome := range []Outcome{OutcomeApproved, OutcomeRejected} {
		for _, who := range []string{"maker@b.example", "MAKER@b.example", " maker@b.example "} {
			if _, err := Decide(s, outcome, who, roles(rbac.Admin, rbac.Finance), "x", t0); !errors.Is(err, ErrSelfApproval) {
				t.Errorf("%s by %q: got %v, want ErrSelfApproval", outcome, who, err)
			}
		}
	}
}

func TestDecide_DifferentCheckerApproves(t *testing.T) {
	s := refund(t)
	d, err := Decide(s, OutcomeApproved, "checker@b.example", roles(rbac.Finance), "", t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	s.Decision = &d
	if s.Status(t0.Add(time.Minute)) != Approved {
		t.Fatalf("status %s", s.Status(t0))
	}
	// Decided once: a second decision is refused whoever makes it.
	if _, err := Decide(s, OutcomeRejected, "other@b.example", roles(rbac.Finance), "no", t0.Add(2*time.Minute)); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second decision: %v", err)
	}
}

func TestDecide_Expiry(t *testing.T) {
	s := refund(t)
	if got := s.Status(s.ExpiresAt.Add(-time.Nanosecond)); got != Pending {
		t.Fatalf("just before expiry: %s", got)
	}
	if got := s.Status(s.ExpiresAt); got != Expired {
		t.Fatalf("at expiry: %s", got)
	}
	if _, err := Decide(s, OutcomeApproved, "checker@b.example", roles(rbac.Finance), "", s.ExpiresAt); !errors.Is(err, ErrExpired) {
		t.Fatalf("approve after expiry: %v", err)
	}
	if _, err := Decide(s, OutcomeWithdrawn, "maker@b.example", nil, "", s.ExpiresAt.Add(time.Hour)); !errors.Is(err, ErrExpired) {
		t.Fatalf("withdraw after expiry: %v", err)
	}
}

func TestDecide_RejectNeedsReason_WithdrawOnlyByMaker(t *testing.T) {
	s := refund(t)
	if _, err := Decide(s, OutcomeRejected, "checker@b.example", roles(rbac.Finance), "  ", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("reject without reason: %v", err)
	}
	if _, err := Decide(s, OutcomeWithdrawn, "checker@b.example", roles(rbac.Admin), "", t0); !errors.Is(err, ErrNotMaker) {
		t.Fatalf("withdraw by someone else: %v", err)
	}
	d, err := Decide(s, OutcomeWithdrawn, "maker@b.example", nil, "raised in error", t0)
	if err != nil || d.Outcome != OutcomeWithdrawn {
		t.Fatalf("withdraw by maker: %v %v", d, err)
	}
	if _, err := Decide(s, OutcomeApproved, "checker@b.example", roles(rbac.Finance), strings.Repeat("x", MaxReason+1), t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overlong reason: %v", err)
	}
}

func TestCanRetry(t *testing.T) {
	s := refund(t)
	now := t0.Add(time.Minute)
	if err := CanRetry(s, "checker@b.example", roles(rbac.Finance), now); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("pending: %v", err)
	}
	s.Decision = &Decision{Outcome: OutcomeApproved, Checker: "checker@b.example"}
	if err := CanRetry(s, "checker@b.example", roles(rbac.Finance), now); err != nil {
		t.Fatalf("approved, not executed: %v", err)
	}
	// Approved requests are retryable after the request's expiry: expiry
	// bounds the decision, not the execution of a decided action.
	if err := CanRetry(s, "checker@b.example", roles(rbac.Finance), s.ExpiresAt.Add(time.Hour)); err != nil {
		t.Fatalf("approved, after expiry: %v", err)
	}
	if err := CanRetry(s, "maker@b.example", roles(rbac.Admin), now); !errors.Is(err, ErrSelfApproval) {
		t.Fatalf("maker retry: %v", err)
	}
	if err := CanRetry(s, "support@b.example", roles(rbac.Support), now); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("support retry: %v", err)
	}
	s.Succeeded = true
	if err := CanRetry(s, "checker@b.example", roles(rbac.Finance), now); !errors.Is(err, ErrAlreadyExecuted) {
		t.Fatalf("already executed: %v", err)
	}
	adj := State{Request: Request{Kind: LedgerAdjustment, Maker: "m", ExpiresAt: t0.Add(time.Hour)}, Decision: &Decision{Outcome: OutcomeApproved}}
	if err := CanRetry(adj, "c", roles(rbac.Finance), now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("recorded-only kind: %v", err)
	}
}

func TestNewRequest_Validation(t *testing.T) {
	cases := map[string]struct {
		kind   Kind
		p      Params
		reason string
	}{
		"no reason":                {RefundTransfer, Params{UserID: "u", TransferID: "t"}, "  "},
		"long reason":              {RefundTransfer, Params{UserID: "u", TransferID: "t"}, strings.Repeat("é", MaxReason+1)},
		"refund without user":      {RefundTransfer, Params{TransferID: "t"}, "r"},
		"refund with extra field":  {RefundTransfer, Params{UserID: "u", TransferID: "t", HoldID: "h"}, "r"},
		"hold without id":          {ReleaseHold, Params{}, "r"},
		"unfreeze with transfer":   {UnfreezeAccount, Params{UserID: "u", TransferID: "t"}, "r"},
		"adjustment zero":          {LedgerAdjustment, Params{OwnerType: "user", OwnerID: "u", AccountType: "wallet", Currency: "EUR", Direction: "CREDIT"}, "r"},
		"adjustment negative":      {LedgerAdjustment, Params{OwnerType: "user", OwnerID: "u", AccountType: "wallet", AmountMinor: -5, Currency: "EUR", Direction: "CREDIT"}, "r"},
		"adjustment bad currency":  {LedgerAdjustment, Params{OwnerType: "user", OwnerID: "u", AccountType: "wallet", AmountMinor: 5, Currency: "eur", Direction: "CREDIT"}, "r"},
		"adjustment bad direction": {LedgerAdjustment, Params{OwnerType: "user", OwnerID: "u", AccountType: "wallet", AmountMinor: 5, Currency: "EUR", Direction: "UP"}, "r"},
		"padded id":                {UnfreezeAccount, Params{UserID: " u"}, "r"},
		"unknown kind":             {Kind("DELETE_CUSTOMER"), Params{UserID: "u"}, "r"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewRequest("id", c.kind, c.p, c.reason, "m@b.example", roles(rbac.Admin), t0, time.Hour); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
}

func TestNewRequest_Targets(t *testing.T) {
	r, err := NewRequest("id", LedgerAdjustment, Params{OwnerType: "user", OwnerID: "u", AccountType: "wallet", AmountMinor: 5, Currency: "EUR", Direction: "DEBIT"}, "r", "m", roles(rbac.Finance), t0, time.Hour)
	if err != nil || r.TargetType != "ledger_account" || r.TargetID != "user:u:wallet:EUR" || !r.ExpiresAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("%+v %v", r, err)
	}
	if AuditAction(RefundTransfer, "approved") != "backoffice.transfer.refund.approved" {
		t.Fatal(AuditAction(RefundTransfer, "approved"))
	}
}
