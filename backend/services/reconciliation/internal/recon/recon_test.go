package recon

import (
	"testing"
	"time"
)

var (
	day = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	// The run happens the next morning.
	morning = day.Add(33 * time.Hour)
)

func etb(n int64) Money { return Money{Minor: n, Currency: "ETB"} }

func ins(transfer string, amount int64, status string, at time.Time) Instruction {
	return Instruction{PayoutID: "p-" + transfer, TransferID: transfer, Amount: etb(amount), Status: status, CreatedAt: at}
}

func byTransfer(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, it := range items {
		m[it.TransferID] = it
	}
	return m
}

func TestMatch_AllThreeAgree(t *testing.T) {
	items := Match(Input{
		ValueDate:    day,
		Statement:    []StatementLine{{PartnerReference: "p-t1", OurReference: "t1", Amount: etb(1000)}},
		Instructions: []Instruction{ins("t1", 1000, "PAID", day.Add(10*time.Hour))},
		Bookings:     []Booking{{TransferID: "t1", Amount: etb(1000)}},
		Now:          morning, Windows: DefaultWindows,
	})
	if len(items) != 1 || items[0].Status != Matched || items[0].MatchedBy != "transfer_id" {
		t.Fatalf("items = %+v", items)
	}
	if s := Summarize(items); s.MatchRate() != 1 {
		t.Fatalf("rate = %v", s.MatchRate())
	}
}

func TestMatch_FallsBackToThePartnersReference(t *testing.T) {
	items := Match(Input{
		ValueDate:    day,
		Statement:    []StatementLine{{PartnerReference: "p-t1", Amount: etb(1000)}}, // partner dropped our reference
		Instructions: []Instruction{ins("t1", 1000, "PAID", day.Add(time.Hour))},
		Bookings:     []Booking{{TransferID: "t1", Amount: etb(1000)}},
		Now:          morning, Windows: DefaultWindows,
	})
	if len(items) != 1 || items[0].Status != Matched || items[0].MatchedBy != "partner_reference" {
		t.Fatalf("items = %+v", items)
	}
}

func TestMatch_EveryKindOfBreak(t *testing.T) {
	old := day.Add(-3 * 24 * time.Hour) // outside every window by the run
	items := byTransfer(Match(Input{
		ValueDate: day,
		Statement: []StatementLine{
			{PartnerReference: "p-amount", OurReference: "amount", Amount: etb(1100)},
			{PartnerReference: "p-dup", OurReference: "dup", Amount: etb(500)},
			{PartnerReference: "p-dup-2", OurReference: "dup", Amount: etb(500)},
			{PartnerReference: "p-unbooked", OurReference: "unbooked", Amount: etb(700)},
			{PartnerReference: "p-failed", OurReference: "failed", Amount: etb(800)},
			{PartnerReference: "mystery", OurReference: "", Amount: etb(9_999)},
		},
		Instructions: []Instruction{
			ins("amount", 1000, "PAID", day.Add(time.Hour)),
			ins("dup", 500, "PAID", day.Add(time.Hour)),
			ins("unbooked", 700, "PAID", old),
			ins("failed", 800, "FAILED", day.Add(time.Hour)),
			ins("vanished", 300, "PAID", day.Add(time.Hour)),
		},
		Bookings: []Booking{
			{TransferID: "amount", Amount: etb(1000)},
			{TransferID: "dup", Amount: etb(500)},
			{TransferID: "vanished", Amount: etb(300)},
		},
		Now:     day.Add(5 * 24 * time.Hour), // long after every window
		Windows: DefaultWindows,
	}))
	want := map[string]Reason{
		"amount":   AmountMismatch,
		"dup":      DuplicateOnStatement,
		"unbooked": NotBooked,
		"failed":   UnexpectedOnStmt,
		"vanished": NotOnStatement,
		"":         UnexpectedOnStmt, // the mystery line
	}
	for transfer, reason := range want {
		it, ok := items[transfer]
		if !ok || it.Status != Break || it.Reason != reason {
			t.Errorf("%q = %+v, want break %s", transfer, it, reason)
		}
	}
	if len(items) != len(want) {
		t.Errorf("got %d items, want %d", len(items), len(want))
	}
}

func TestMatch_InsideTheWindowsIsPendingNotABreak(t *testing.T) {
	late := day.Add(23 * time.Hour)
	items := byTransfer(Match(Input{
		ValueDate:    day,
		Statement:    []StatementLine{{PartnerReference: "p-paid", OurReference: "paid", Amount: etb(700)}},
		Instructions: []Instruction{ins("paid", 700, "PAID", late), ins("unreported", 300, "PAID", late)},
		Now:          morning, Windows: DefaultWindows,
	}))
	if items["paid"].Status != Pending || items["unreported"].Status != Pending {
		t.Fatalf("items = %+v", items)
	}
	if s := Summarize(Match(Input{ValueDate: day, Instructions: []Instruction{ins("x", 1, "PAID", late)}, Now: morning, Windows: DefaultWindows})); s.MatchRate() != 1 || s.Pending != 1 {
		t.Fatalf("pending must not lower the match rate: %+v", s)
	}
}

func TestMatch_OnlyTheValueDatesInstructionsAreExpected(t *testing.T) {
	items := Match(Input{
		ValueDate: day,
		Instructions: []Instruction{
			ins("yesterday", 100, "PAID", day.Add(-time.Hour)),     // belongs to the previous run
			ins("tomorrow", 100, "PAID", day.Add(25*time.Hour)),    // belongs to the next run
			ins("pending", 100, "PENDING", day.Add(-48*time.Hour)), // not settled, not expected
		},
		Now: morning, Windows: DefaultWindows,
	})
	if len(items) != 0 {
		t.Fatalf("items = %+v", items)
	}
}

func TestMatch_ALateSettlementOfAnOlderPayoutStillMatches(t *testing.T) {
	items := Match(Input{
		ValueDate:    day,
		Statement:    []StatementLine{{PartnerReference: "p-old", OurReference: "old", Amount: etb(400)}},
		Instructions: []Instruction{ins("old", 400, "PAID", day.Add(-20*time.Hour))},
		Bookings:     []Booking{{TransferID: "old", Amount: etb(400)}},
		Now:          morning, Windows: DefaultWindows,
	})
	if len(items) != 1 || items[0].Status != Matched {
		t.Fatalf("items = %+v", items)
	}
}
