// Package limits is the limits engine: what a sender may send, by account
// tier, per transfer, per day and per month, and what the payout partner
// itself allows. A transfer over a limit is refused before any money moves,
// with a reason that tells the sender what they can still do.
//
// The figures are a Policy, loaded from configuration, so compliance can
// change them without a code change. DefaultPolicy is the starting point; its
// partner caps are placeholders to verify against the official text (NBE
// e-money wallet rules) before launch.
package limits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Tier is an account tier: how far a sender's verification and risk review
// has taken them.
type Tier string

// Tiers. Every verified sender starts as TierStandard; a person in the back
// office moves a sender to TierEnhanced after extra checks (source of funds).
const (
	TierStandard Tier = "STANDARD"
	TierEnhanced Tier = "ENHANCED"
)

// Refusal codes, stable for the apps.
const (
	CodePerTransfer = "LIMIT_PER_TRANSFER"
	CodeDaily       = "LIMIT_DAILY"
	CodeMonthly     = "LIMIT_MONTHLY"
	CodePartnerCap  = "LIMIT_PARTNER"
	CodeCurrency    = "LIMIT_CURRENCY"
)

// Windows the daily and monthly limits are measured over (rolling).
const (
	DayWindow   = 24 * time.Hour
	MonthWindow = 30 * 24 * time.Hour
)

// Limit is one tier's caps in minor units of the policy currency. Zero means
// "none allowed", never "unlimited": an unset cap must not open the door.
type Limit struct {
	PerTransfer int64 `json:"per_transfer"`
	Daily       int64 `json:"daily"`
	Monthly     int64 `json:"monthly"`
}

// Policy is the whole limit table.
type Policy struct {
	// Currency the figures are in. A transfer in another currency is
	// refused (fail closed) until a policy for it exists.
	Currency string         `json:"currency"`
	Tiers    map[Tier]Limit `json:"tiers"`
	// PartnerPerTransfer caps one payout by partner (the part of the payee
	// account before ":"), in the policy currency.
	PartnerPerTransfer map[string]int64 `json:"partner_per_transfer"`
}

// DefaultPolicy is the built-in table (EUR, minor units).
func DefaultPolicy() Policy {
	return Policy{
		Currency: "EUR",
		Tiers: map[Tier]Limit{
			TierStandard: {PerTransfer: 200_000, Daily: 300_000, Monthly: 1_000_000},
			TierEnhanced: {PerTransfer: 1_000_000, Daily: 1_500_000, Monthly: 5_000_000},
		},
		// Placeholders: verify the real caps with the partner contract and the
		// NBE directive before launch.
		PartnerPerTransfer: map[string]int64{"telebirr": 150_000},
	}
}

// ParsePolicy reads a policy from JSON and checks it is usable.
func ParsePolicy(raw []byte) (Policy, error) {
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return Policy{}, fmt.Errorf("limits: policy: %w", err)
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// Validate rejects a policy that would silently allow too much or nothing.
func (p Policy) Validate() error {
	if len(p.Currency) != 3 {
		return errors.New("limits: policy needs a 3-letter currency")
	}
	if _, ok := p.Tiers[TierStandard]; !ok {
		return errors.New("limits: policy needs a STANDARD tier")
	}
	for t, l := range p.Tiers {
		if l.PerTransfer <= 0 || l.Daily <= 0 || l.Monthly <= 0 {
			return fmt.Errorf("limits: tier %s needs positive caps", t)
		}
		if l.PerTransfer > l.Daily || l.Daily > l.Monthly {
			return fmt.Errorf("limits: tier %s must have per-transfer <= daily <= monthly", t)
		}
	}
	for partner, c := range p.PartnerPerTransfer {
		if c <= 0 {
			return fmt.Errorf("limits: partner %s needs a positive cap", partner)
		}
	}
	return nil
}

// Spent is what a sender has already committed.
type Spent struct{ Day, Month int64 }

// Spends reads what a sender has sent in the windows, in one currency,
// ignoring the transfer being checked (a retried check must not count twice).
type Spends interface {
	SpentSince(ctx context.Context, userID, currency, exceptTransferID string, now time.Time) (Spent, error)
}

// Tiers reads a sender's tier.
type Tiers interface {
	TierOf(ctx context.Context, userID string) (Tier, error)
}

// Verdict is the engine's answer.
type Verdict struct {
	Allowed bool
	Code    string // set when refused
	Reason  string // plain language for the sender, set when refused
}

// Engine applies a Policy.
type Engine struct {
	Policy Policy
	Spends Spends
	Tiers  Tiers
	Now    func() time.Time
}

// Check decides whether userID may send amountMinor in currency to payee
// ("<partner>:<account>", may be empty). Errors mean it could not decide: the
// caller must not treat that as allowed.
func (e *Engine) Check(ctx context.Context, transferID, userID string, amountMinor int64, currency, payee string) (Verdict, error) {
	p := e.Policy
	if currency != p.Currency {
		return refuse(CodeCurrency, "We can't send money in this currency yet."), nil
	}
	tier, err := e.Tiers.TierOf(ctx, userID)
	if err != nil {
		return Verdict{}, fmt.Errorf("limits: tier: %w", err)
	}
	lim, ok := p.Tiers[tier]
	if !ok {
		lim = p.Tiers[TierStandard]
	}

	if amountMinor > lim.PerTransfer {
		return refuse(CodePerTransfer, fmt.Sprintf("The most you can send in one transfer is %s. Please send a smaller amount.", money(lim.PerTransfer, currency))), nil
	}
	if partner, _, found := strings.Cut(payee, ":"); found {
		if cap, capped := p.PartnerPerTransfer[partner]; capped && amountMinor > cap {
			return refuse(CodePartnerCap, fmt.Sprintf("The recipient's wallet can receive at most %s in one transfer. Please send a smaller amount.", money(cap, currency))), nil
		}
	}

	spent, err := e.Spends.SpentSince(ctx, userID, currency, transferID, e.Now())
	if err != nil {
		return Verdict{}, fmt.Errorf("limits: spent: %w", err)
	}
	if spent.Day+amountMinor > lim.Daily {
		return refuse(CodeDaily, fmt.Sprintf("This is over your daily limit of %s. You can send up to %s more today.", money(lim.Daily, currency), money(left(lim.Daily, spent.Day), currency))), nil
	}
	if spent.Month+amountMinor > lim.Monthly {
		return refuse(CodeMonthly, fmt.Sprintf("This is over your monthly limit of %s. You can send up to %s more this month.", money(lim.Monthly, currency), money(left(lim.Monthly, spent.Month), currency))), nil
	}
	return Verdict{Allowed: true}, nil
}

func refuse(code, reason string) Verdict { return Verdict{Code: code, Reason: reason} }

func left(limit, spent int64) int64 {
	if spent >= limit {
		return 0
	}
	return limit - spent
}

func money(minor int64, currency string) string {
	sym := currency + " "
	if currency == "EUR" {
		sym = "€"
	}
	return fmt.Sprintf("%s%d.%02d", sym, minor/100, minor%100)
}
