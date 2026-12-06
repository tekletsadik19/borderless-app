// Package monitoring is transaction monitoring: versioned rules that look for
// money-laundering and fraud typologies across a sender's and a recipient's
// activity, a customer risk score, and the cases the hits open. Every
// decision records which rules fired, at which version, on what evidence, so
// it can be explained to a reviewer or a regulator afterwards.
//
// Rules are pure functions of Facts; the engine gathers the facts. A rule
// that hits never says "suspicious" to the sender: the reason is the neutral
// review message (telling someone they were flagged is tipping off).
package monitoring

import (
	"fmt"
	"time"
)

// Risk is a corridor's (payout partner's) risk class.
type Risk string

// Risk classes.
const (
	RiskLow    Risk = "LOW"
	RiskMedium Risk = "MEDIUM"
	RiskHigh   Risk = "HIGH"
)

// Transfer is the transfer being assessed.
type Transfer struct {
	ID, UserID  string
	AmountMinor int64
	Currency    string
	// Payee is "<partner>:<account>"; empty for moves with no third party.
	Payee string
}

// Event is one earlier transfer of the same sender.
type Event struct {
	TransferID  string
	AmountMinor int64
	Payee       string
	At          time.Time
}

// Facts is everything a rule may look at.
type Facts struct {
	Now      time.Time
	Transfer Transfer
	// Recent is the sender's other transfers in the last 72 hours.
	Recent []Event
	// SendersToPayee counts the other distinct senders who sent to this payee
	// in the last 7 days.
	SendersToPayee int
	// PayeeKnown is whether this sender has sent to this payee before.
	PayeeKnown bool
	// PriorCases counts cases opened on this sender in the last 90 days.
	PriorCases int
	Corridor   Risk
}

// Hit is one rule firing.
type Hit struct {
	Rule    string
	Version int
	// Weight adds to the customer risk score.
	Weight int
	// Hold sends the transfer to review; without it the hit only raises the score.
	Hold bool
	// Evidence is what the rule saw: it is stored with the case.
	Evidence map[string]any
}

// Rule is one versioned typology check. Change a rule by raising Version,
// never by editing a version that has already decided transfers.
type Rule interface {
	ID() string
	Version() int
	Eval(Facts) *Hit
}

// Amounts in minor units of EUR, the only source currency today.
const (
	structuringFloor   = 70_000  // EUR 700
	structuringCeiling = 100_000 // EUR 1,000: the review threshold
	newPayeeAmount     = 75_000  // EUR 750
)

// Rule IDs.
const (
	RuleStructuring  = "STRUCTURING"
	RuleSpread       = "RECIPIENT_SPREAD"
	RuleFanIn        = "MULE_FAN_IN"
	RuleNewPayeeBig  = "NEW_PAYEE_HIGH_AMOUNT"
	RuleCorridorRisk = "CORRIDOR_RISK"
)

// DefaultRules is the current rule set.
func DefaultRules() []Rule {
	return []Rule{structuring{}, spread{}, fanIn{}, newPayeeBig{}, corridor{}}
}

// structuring: three or more transfers just under the review threshold within
// 72 hours, this one included.
type structuring struct{}

func (structuring) ID() string   { return RuleStructuring }
func (structuring) Version() int { return 1 }
func (structuring) Eval(f Facts) *Hit {
	near := func(a int64) bool { return a >= structuringFloor && a <= structuringCeiling }
	if !near(f.Transfer.AmountMinor) {
		return nil
	}
	n, total := 1, f.Transfer.AmountMinor
	for _, e := range f.Recent {
		if near(e.AmountMinor) {
			n++
			total += e.AmountMinor
		}
	}
	if n < 3 {
		return nil
	}
	return &Hit{Rule: RuleStructuring, Version: 1, Weight: 40, Hold: true,
		Evidence: map[string]any{"transfers_near_threshold": n, "total_minor": total, "window_hours": 72}}
}

// spread: money going to many different recipients in a day.
type spread struct{}

func (spread) ID() string   { return RuleSpread }
func (spread) Version() int { return 1 }
func (spread) Eval(f Facts) *Hit {
	seen := map[string]bool{f.Transfer.Payee: f.Transfer.Payee != ""}
	for _, e := range f.Recent {
		if f.Now.Sub(e.At) <= 24*time.Hour && e.Payee != "" {
			seen[e.Payee] = true
		}
	}
	if len(seen) < 4 {
		return nil
	}
	return &Hit{Rule: RuleSpread, Version: 1, Weight: 30, Hold: true,
		Evidence: map[string]any{"distinct_recipients_24h": len(seen)}}
}

// fanIn: many unrelated senders paying one recipient is the mule signal.
type fanIn struct{}

func (fanIn) ID() string   { return RuleFanIn }
func (fanIn) Version() int { return 1 }
func (fanIn) Eval(f Facts) *Hit {
	if f.Transfer.Payee == "" || f.SendersToPayee < 3 { // these three plus this sender: four
		return nil
	}
	return &Hit{Rule: RuleFanIn, Version: 1, Weight: 50, Hold: true,
		Evidence: map[string]any{"other_senders_7d": f.SendersToPayee, "payee": f.Transfer.Payee}}
}

// newPayeeBig: a large first payment to someone new. (The issue also names a
// new device; devices are not known to this service yet, so a new recipient
// stands in until the app reports one.)
type newPayeeBig struct{}

func (newPayeeBig) ID() string   { return RuleNewPayeeBig }
func (newPayeeBig) Version() int { return 1 }
func (newPayeeBig) Eval(f Facts) *Hit {
	if f.Transfer.Payee == "" || f.PayeeKnown || f.Transfer.AmountMinor < newPayeeAmount {
		return nil
	}
	return &Hit{Rule: RuleNewPayeeBig, Version: 1, Weight: 20, Hold: false,
		Evidence: map[string]any{"amount_minor": f.Transfer.AmountMinor}}
}

// corridor: payouts through a higher-risk partner count for more.
type corridor struct{}

func (corridor) ID() string   { return RuleCorridorRisk }
func (corridor) Version() int { return 1 }
func (corridor) Eval(f Facts) *Hit {
	switch f.Corridor {
	case RiskHigh:
		return &Hit{Rule: RuleCorridorRisk, Version: 1, Weight: 30, Evidence: map[string]any{"corridor": string(f.Corridor)}}
	case RiskMedium:
		return &Hit{Rule: RuleCorridorRisk, Version: 1, Weight: 10, Evidence: map[string]any{"corridor": string(f.Corridor)}}
	}
	return nil
}

// ReviewScore is the customer risk score at which a transfer goes to
// enhanced due diligence even if no single rule asked for a hold.
const ReviewScore = 60

// Score is the customer risk score for a transfer: the weights of the rules
// that fired, plus 15 for each case opened on the sender in the last 90 days
// (at most 45), so repeat behaviour weighs more.
func Score(hits []Hit, priorCases int) int {
	s := 0
	for _, h := range hits {
		s += h.Weight
	}
	if priorCases > 3 {
		priorCases = 3
	}
	return s + 15*priorCases
}

// Reason is what the sender is told when a transfer is sent to review.
const Reason = "We're doing a quick review before this transfer goes through."

func (h Hit) String() string { return fmt.Sprintf("%s v%d", h.Rule, h.Version) }
