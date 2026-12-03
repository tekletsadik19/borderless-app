package simulated

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
)

type scenarios map[string]string // target_ref -> scenario, capability STATEMENT only

func (s scenarios) GetMode(context.Context, string, string) (adapters.Mode, bool, error) {
	return "", false, nil
}

func (s scenarios) ActiveScenario(_ context.Context, capability, _, target string) (string, bool, error) {
	if capability != CapabilityStatement {
		return "", false, nil
	}
	v, ok := s[target]
	return v, ok, nil
}

type payouts []postgres.PayoutRecord

func (p payouts) ListPayouts(context.Context, string, time.Time, time.Time) ([]postgres.PayoutRecord, error) {
	return p, nil
}

func rec(id, transfer, status string, amount int64) postgres.PayoutRecord {
	return postgres.PayoutRecord{ID: id, TransferID: transfer, Status: status, AmountMinorUnits: amount, Currency: "ETB"}
}

var day = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

func TestStatement_ReportsOnlyPaidPayouts(t *testing.T) {
	src := &StatementSource{Registry: scenarios{}, Payouts: payouts{rec("p1", "t1", "PAID", 1000), rec("p2", "t2", "FAILED", 2000), rec("p3", "t3", "PAID", 3000)}}
	st, err := src.GetPayoutStatement(context.Background(), "telebirr", day)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Lines) != 2 || st.Lines[0].OurReference != "t1" || st.Lines[1].PartnerReference != "p3" || !st.Simulated {
		t.Fatalf("lines = %+v", st.Lines)
	}
	if !strings.Contains(string(st.Raw), "p3,t3,3000,ETB,2026-11-30") || st.ContentType != "text/csv" {
		t.Fatalf("raw = %q", st.Raw)
	}
}

func TestStatement_ScenariosMakeItDisagree(t *testing.T) {
	src := &StatementSource{
		Registry: scenarios{"t1": StatementMissing, "t2": StatementAmountOff, "t3": StatementDuplicate, "*": StatementUnexpected},
		Payouts:  payouts{rec("p1", "t1", "PAID", 1000), rec("p2", "t2", "PAID", 2000), rec("p3", "t3", "PAID", 3000)},
	}
	st, err := src.GetPayoutStatement(context.Background(), "telebirr", day)
	if err != nil {
		t.Fatal(err)
	}
	byRef := map[string][]adapters.StatementLine{}
	for _, l := range st.Lines {
		byRef[l.OurReference] = append(byRef[l.OurReference], l)
	}
	if len(byRef["t1"]) != 0 {
		t.Error("MISSING still reported")
	}
	if l := byRef["t2"]; len(l) != 1 || l[0].Amount.AmountMinorUnits != 2100 {
		t.Errorf("AMOUNT_MISMATCH = %+v", l)
	}
	if len(byRef["t3"]) != 2 {
		t.Errorf("DUPLICATE = %+v", byRef["t3"])
	}
	if len(byRef[""]) != 1 {
		t.Errorf("UNEXPECTED = %+v", byRef[""])
	}
}
