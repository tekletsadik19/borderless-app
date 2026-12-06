package monitoring

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// Step is one simulated transfer, At after the scenario's start.
type Step struct {
	At          time.Duration
	User        string
	AmountMinor int64
	Payee       string
}

// Scenario is simulated traffic and what it must produce: the rules that must
// fire on the last step, and whether it must open a case.
type Scenario struct {
	Name     string
	Steps    []Step
	WantRule string // "" = no rule fires on the last step
	WantCase bool
}

// Result is how a scenario went.
type Result struct {
	Scenario   string
	Last       Assessment
	Pass       bool
	Mismatches []string
}

// Backtest replays the scenarios, each on fresh state, through rules and
// reports whether each produced the expected case. It is how a rule change is
// checked before it ships: run it over the typology scenarios plus recorded
// traffic.
func Backtest(ctx context.Context, rules []Rule, corridor map[string]Risk, scenarios []Scenario) ([]Result, error) {
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	var out []Result
	for _, sc := range scenarios {
		var now time.Time
		n := 0
		eng := &Engine{
			Store: NewMemStore(), Rules: rules, Corridor: corridor,
			NewID: func() string { n++; return "case-" + strconv.Itoa(n) },
			Now:   func() time.Time { return now },
		}
		var last Assessment
		for i, s := range sc.Steps {
			now = start.Add(s.At)
			a, err := eng.Assess(ctx, Transfer{ID: fmt.Sprintf("%s-%d", sc.Name, i), UserID: s.User, AmountMinor: s.AmountMinor, Currency: "EUR", Payee: s.Payee})
			if err != nil {
				return nil, fmt.Errorf("scenario %s step %d: %w", sc.Name, i, err)
			}
			last = a
		}
		r := Result{Scenario: sc.Name, Last: last, Pass: true}
		fired := false
		for _, h := range last.Hits {
			if h.Rule == sc.WantRule {
				fired = true
			}
		}
		if sc.WantRule != "" && !fired {
			r.Mismatches = append(r.Mismatches, "rule "+sc.WantRule+" did not fire")
		}
		if sc.WantRule == "" && len(last.Hits) > 0 {
			r.Mismatches = append(r.Mismatches, fmt.Sprintf("unexpected hits %v", last.Hits))
		}
		if (last.CaseID != "") != sc.WantCase {
			r.Mismatches = append(r.Mismatches, fmt.Sprintf("case opened = %v, want %v", last.CaseID != "", sc.WantCase))
		}
		r.Pass = len(r.Mismatches) == 0
		out = append(out, r)
	}
	return out, nil
}

// Typologies is the scenario set every rule change must keep passing: one per
// typology, plus ordinary traffic that must stay quiet.
func Typologies() []Scenario {
	h := time.Hour
	return []Scenario{
		{Name: "ordinary", WantCase: false, Steps: []Step{
			{0, "u1", 20_000, "telebirr:a"}, {24 * h, "u1", 30_000, "telebirr:a"}}},
		{Name: "structuring", WantRule: RuleStructuring, WantCase: true, Steps: []Step{
			{0, "u1", 95_000, "telebirr:a"}, {20 * h, "u1", 90_000, "telebirr:a"}, {40 * h, "u1", 99_000, "telebirr:a"}}},
		{Name: "spread", WantRule: RuleSpread, WantCase: true, Steps: []Step{
			{0, "u1", 10_000, "telebirr:a"}, {h, "u1", 10_000, "telebirr:b"}, {2 * h, "u1", 10_000, "telebirr:c"}, {3 * h, "u1", 10_000, "telebirr:d"}}},
		{Name: "mule_fan_in", WantRule: RuleFanIn, WantCase: true, Steps: []Step{
			{0, "s1", 10_000, "telebirr:mule"}, {h, "s2", 10_000, "telebirr:mule"}, {2 * h, "s3", 10_000, "telebirr:mule"}, {3 * h, "s4", 10_000, "telebirr:mule"}}},
		{Name: "new_payee_high_amount_alone_is_only_scored", WantRule: RuleNewPayeeBig, WantCase: false, Steps: []Step{
			{0, "u1", 80_000, "telebirr:new"}}},
	}
}
