package limits

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeSpends struct {
	spent  Spent
	err    error
	except string
}

func (f *fakeSpends) SpentSince(_ context.Context, _, _, except string, _ time.Time) (Spent, error) {
	f.except = except
	return f.spent, f.err
}

type fakeTiers struct {
	tier Tier
	err  error
}

func (f fakeTiers) TierOf(context.Context, string) (Tier, error) { return f.tier, f.err }

func engine(tier Tier, spent Spent) *Engine {
	return &Engine{Policy: DefaultPolicy(), Spends: &fakeSpends{spent: spent}, Tiers: fakeTiers{tier: tier}, Now: time.Now}
}

func TestCheck_LimitTablePerTier(t *testing.T) {
	cases := []struct {
		name   string
		tier   Tier
		amount int64
		spent  Spent
		payee  string
		code   string // "" = allowed
	}{
		{"standard under all", TierStandard, 50_000, Spent{}, "", ""},
		{"standard at per-transfer cap", TierStandard, 200_000, Spent{}, "", ""},
		{"standard over per-transfer", TierStandard, 200_001, Spent{}, "", CodePerTransfer},
		{"standard daily reached", TierStandard, 100_000, Spent{Day: 250_000, Month: 250_000}, "", CodeDaily},
		{"standard exactly daily", TierStandard, 50_000, Spent{Day: 250_000, Month: 250_000}, "", ""},
		{"standard monthly reached", TierStandard, 100_000, Spent{Day: 0, Month: 950_000}, "", CodeMonthly},
		{"enhanced above standard cap", TierEnhanced, 500_000, Spent{}, "", ""},
		{"enhanced over per-transfer", TierEnhanced, 1_000_001, Spent{}, "", CodePerTransfer},
		{"enhanced daily reached", TierEnhanced, 600_000, Spent{Day: 1_000_000, Month: 1_000_000}, "", CodeDaily},
		{"partner cap", TierEnhanced, 150_001, Spent{}, "telebirr:911", CodePartnerCap},
		{"partner at cap", TierEnhanced, 150_000, Spent{}, "telebirr:911", ""},
		{"uncapped partner", TierEnhanced, 500_000, Spent{}, "other:1", ""},
		{"unknown tier is standard", Tier("MYSTERY"), 200_001, Spent{}, "", CodePerTransfer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, err := engine(c.tier, c.spent).Check(context.Background(), "t1", "u1", c.amount, "EUR", c.payee)
			if err != nil {
				t.Fatal(err)
			}
			if c.code == "" {
				if !v.Allowed {
					t.Fatalf("refused: %+v", v)
				}
				return
			}
			if v.Allowed || v.Code != c.code || v.Reason == "" {
				t.Fatalf("verdict = %+v, want %s", v, c.code)
			}
		})
	}
}

func TestCheck_ReasonSaysWhatIsLeft(t *testing.T) {
	v, _ := engine(TierStandard, Spent{Day: 250_000, Month: 250_000}).Check(context.Background(), "t", "u", 100_000, "EUR", "")
	if !strings.Contains(v.Reason, "€3000.00") || !strings.Contains(v.Reason, "€500.00 more today") {
		t.Fatalf("reason = %q", v.Reason)
	}
}

func TestCheck_OtherCurrencyIsRefused(t *testing.T) {
	v, err := engine(TierStandard, Spent{}).Check(context.Background(), "t", "u", 100, "USD", "")
	if err != nil || v.Allowed || v.Code != CodeCurrency {
		t.Fatalf("verdict = %+v, %v", v, err)
	}
}

func TestCheck_ExcludesTheTransferBeingChecked(t *testing.T) {
	sp := &fakeSpends{}
	e := &Engine{Policy: DefaultPolicy(), Spends: sp, Tiers: fakeTiers{tier: TierStandard}, Now: time.Now}
	if _, err := e.Check(context.Background(), "t-77", "u", 100, "EUR", ""); err != nil {
		t.Fatal(err)
	}
	if sp.except != "t-77" {
		t.Fatalf("except = %q", sp.except)
	}
}

func TestCheck_CannotDecideIsAnError(t *testing.T) {
	boom := errors.New("db down")
	e := &Engine{Policy: DefaultPolicy(), Spends: &fakeSpends{err: boom}, Tiers: fakeTiers{tier: TierStandard}, Now: time.Now}
	if v, err := e.Check(context.Background(), "t", "u", 100, "EUR", ""); err == nil || v.Allowed {
		t.Fatalf("spends error: %+v, %v", v, err)
	}
	e = &Engine{Policy: DefaultPolicy(), Spends: &fakeSpends{}, Tiers: fakeTiers{err: boom}, Now: time.Now}
	if v, err := e.Check(context.Background(), "t", "u", 100, "EUR", ""); err == nil || v.Allowed {
		t.Fatalf("tier error: %+v, %v", v, err)
	}
}

func TestPolicy_Validation(t *testing.T) {
	if err := DefaultPolicy().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []string{
		`{"currency":"EUR","tiers":{}}`,
		`{"currency":"EUR","tiers":{"STANDARD":{"per_transfer":0,"daily":1,"monthly":1}}}`,
		`{"currency":"EUR","tiers":{"STANDARD":{"per_transfer":5,"daily":3,"monthly":9}}}`,
		`{"currency":"EUR","tiers":{"STANDARD":{"per_transfer":1,"daily":2,"monthly":3}},"partner_per_transfer":{"x":0}}`,
		`{"currency":"E","tiers":{"STANDARD":{"per_transfer":1,"daily":2,"monthly":3}}}`,
		`not json`,
	}
	for _, raw := range bad {
		if _, err := ParsePolicy([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := ParsePolicy([]byte(`{"currency":"EUR","tiers":{"STANDARD":{"per_transfer":1,"daily":2,"monthly":3}}}`)); err != nil {
		t.Fatal(err)
	}
}
