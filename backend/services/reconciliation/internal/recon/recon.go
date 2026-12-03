// Package recon is the matching engine: for one payout partner and value
// date it pairs three independent records of every payout and decides
// whether they agree.
//
//   - Statement: what the partner says it paid (its daily statement).
//   - Instructed: what we told the partner to pay (partner-adapters).
//   - Booked: what we recorded in the ledger (the payout credit).
//
// Pairing goes from strongest to weakest key and records which one was
// used: the transfer ID the partner echoes back, else the partner's own
// reference matched to our payout ID. Ambiguous candidates are never
// forced into a match. Items still inside their settlement or booking
// window are pending, not breaks, so operations only see real problems.
package recon

import (
	"fmt"
	"sort"
	"time"
)

// Money is an amount in minor units.
type Money struct {
	Minor    int64
	Currency string
}

func (m Money) String() string { return fmt.Sprintf("%d %s", m.Minor, m.Currency) }

// StatementLine is one payout on the partner's statement.
type StatementLine struct {
	PartnerReference string
	OurReference     string // transfer ID, may be empty
	Amount           Money
}

// Instruction is a payout we instructed.
type Instruction struct {
	PayoutID   string
	TransferID string
	Amount     Money
	Status     string // PENDING | PAID | FAILED
	CreatedAt  time.Time
}

// Booking is the ledger's payout credit for a transfer.
type Booking struct {
	TransferID string
	Amount     Money
}

// Status of an item.
type Status string

// Statuses.
const (
	Matched Status = "MATCHED"
	Pending Status = "PENDING"
	Break   Status = "BREAK"
)

// Reason a break happened.
type Reason string

// Break reasons.
const (
	AmountMismatch       Reason = "AMOUNT_MISMATCH"
	NotOnStatement       Reason = "NOT_ON_STATEMENT"
	NotBooked            Reason = "NOT_BOOKED"
	UnexpectedOnStmt     Reason = "UNEXPECTED_ON_STATEMENT"
	DuplicateOnStatement Reason = "DUPLICATE_ON_STATEMENT"
)

// Item is the outcome for one payout.
type Item struct {
	TransferID string
	Status     Status
	Reason     Reason // set for breaks
	MatchedBy  string // "transfer_id" | "partner_reference" | ""
	Statement  *Money
	Instructed *Money
	Booked     *Money
	Detail     string
}

// Windows bound how long a mismatch may be legitimate.
type Windows struct {
	// Settlement: how long after we instruct a payout it may take to
	// appear on a statement.
	Settlement time.Duration
	// Booking: how long after we instruct a payout the ledger may take to
	// book it (the saga retries booking for up to 24h).
	Booking time.Duration
}

// DefaultWindows suit the simulated partners and the saga's retry budget.
var DefaultWindows = Windows{Settlement: 48 * time.Hour, Booking: 25 * time.Hour}

// Input is everything one run looks at.
type Input struct {
	ValueDate time.Time // UTC midnight
	Statement []StatementLine
	// Instructions should cover a few days before the value date too, so
	// a late settlement of an older payout still finds its instruction;
	// only those created on the value date are expected on the statement.
	Instructions []Instruction
	Bookings     []Booking
	Now          time.Time
	Windows      Windows
}

// Match reconciles one partner and value date. The result is sorted by
// transfer ID (unmatched statement lines by their partner reference).
func Match(in Input) []Item {
	day := in.ValueDate.UTC()
	dayEnd := day.Add(24 * time.Hour)

	byTransfer := map[string]Instruction{}
	byPayout := map[string]Instruction{}
	for _, ins := range in.Instructions {
		byTransfer[ins.TransferID] = ins
		byPayout[ins.PayoutID] = ins
	}
	booked := map[string]Money{}
	for _, b := range in.Bookings {
		m := booked[b.TransferID]
		booked[b.TransferID] = Money{Minor: m.Minor + b.Amount.Minor, Currency: b.Amount.Currency}
	}

	// Pair statement lines to transfers.
	type paired struct {
		lines []StatementLine
		by    string
	}
	stmt := map[string]*paired{}
	var orphans []StatementLine
	for _, l := range in.Statement {
		key, by := "", ""
		if _, ok := byTransfer[l.OurReference]; ok && l.OurReference != "" {
			key, by = l.OurReference, "transfer_id"
		} else if ins, ok := byPayout[l.PartnerReference]; ok {
			key, by = ins.TransferID, "partner_reference"
		}
		if key == "" {
			orphans = append(orphans, l)
			continue
		}
		p := stmt[key]
		if p == nil {
			p = &paired{by: by}
			stmt[key] = p
		}
		p.lines = append(p.lines, l)
	}

	var items []Item
	seen := map[string]bool{}

	for transfer, p := range stmt {
		seen[transfer] = true
		ins := byTransfer[transfer]
		it := Item{TransferID: transfer, MatchedBy: p.by, Statement: ptr(p.lines[0].Amount), Instructed: ptr(ins.Amount)}
		if b, ok := booked[transfer]; ok {
			it.Booked = ptr(b)
		}
		switch {
		case len(p.lines) > 1:
			it.Status, it.Reason = Break, DuplicateOnStatement
			it.Detail = fmt.Sprintf("reported %d times", len(p.lines))
		case ins.Status == "FAILED":
			it.Status, it.Reason = Break, UnexpectedOnStmt
			it.Detail = "the partner reports paying a payout we recorded as failed"
		case it.Booked == nil:
			if in.Now.Before(ins.CreatedAt.Add(in.Windows.Booking)) {
				it.Status, it.Detail = Pending, "paid by the partner; booking still within its window"
			} else {
				it.Status, it.Reason = Break, NotBooked
				it.Detail = "the partner paid it but the ledger has no payout booking"
			}
		case *it.Statement != ins.Amount || *it.Booked != ins.Amount:
			it.Status, it.Reason = Break, AmountMismatch
			it.Detail = fmt.Sprintf("statement %s, instructed %s, booked %s", it.Statement, it.Instructed, it.Booked)
		default:
			it.Status = Matched
		}
		items = append(items, it)
	}

	// Instructed on the value date but not on the statement.
	for _, ins := range in.Instructions {
		if seen[ins.TransferID] || ins.Status == "FAILED" || ins.CreatedAt.Before(day) || !ins.CreatedAt.Before(dayEnd) {
			continue
		}
		seen[ins.TransferID] = true
		it := Item{TransferID: ins.TransferID, Instructed: ptr(ins.Amount)}
		if b, ok := booked[ins.TransferID]; ok {
			it.Booked = ptr(b)
		}
		if in.Now.Before(ins.CreatedAt.Add(in.Windows.Settlement)) {
			it.Status, it.Detail = Pending, "not on the statement yet; still within the settlement window"
		} else {
			it.Status, it.Reason = Break, NotOnStatement
			it.Detail = "instructed but never reported by the partner"
		}
		items = append(items, it)
	}

	for _, l := range orphans {
		items = append(items, Item{
			TransferID: l.OurReference, Status: Break, Reason: UnexpectedOnStmt, Statement: ptr(l.Amount),
			Detail: fmt.Sprintf("partner reference %q matches no payout we instructed", l.PartnerReference),
		})
	}

	sort.SliceStable(items, func(i, j int) bool { return items[i].TransferID < items[j].TransferID })
	return items
}

func ptr(m Money) *Money { return &m }

// Summary counts a run's items.
type Summary struct {
	Matched, Pending, Breaks int
}

// Summarize counts items by status.
func Summarize(items []Item) Summary {
	var s Summary
	for _, it := range items {
		switch it.Status {
		case Matched:
			s.Matched++
		case Pending:
			s.Pending++
		case Break:
			s.Breaks++
		}
	}
	return s
}

// MatchRate is matched / (matched + breaks); pending items don't count
// yet. A run with nothing decided yet has a rate of 1.
func (s Summary) MatchRate() float64 {
	if s.Matched+s.Breaks == 0 {
		return 1
	}
	return float64(s.Matched) / float64(s.Matched+s.Breaks)
}
