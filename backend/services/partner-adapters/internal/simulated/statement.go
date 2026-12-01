package simulated

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
)

// CapabilityStatement is the scenario capability the ops panel uses to
// make a simulated statement disagree with our records, so reconciliation
// can be demonstrated and tested. target_ref is a transfer ID, or '*'.
const CapabilityStatement = "STATEMENT"

// Statement scenarios.
const (
	StatementMissing    = "MISSING"         // the partner omits the payout
	StatementAmountOff  = "AMOUNT_MISMATCH" // reports 1.00 more than paid
	StatementDuplicate  = "DUPLICATE"       // reports it twice
	StatementUnexpected = "UNEXPECTED"      // '*': adds a payout we never instructed
)

// PayoutLister reads our payout records (postgres.TransactionsStore).
type PayoutLister interface {
	ListPayouts(ctx context.Context, partnerID string, from, to time.Time) ([]postgres.PayoutRecord, error)
}

// StatementSource is the simulated partner's daily statement: every
// payout it settled (PAID) on the value date, rendered as the CSV a real
// partner would drop on SFTP.
type StatementSource struct {
	Registry registry.Store
	Payouts  PayoutLister
}

var _ adapters.PayoutStatementSource = (*StatementSource)(nil)

// GetPayoutStatement implements adapters.PayoutStatementSource.
func (s *StatementSource) GetPayoutStatement(ctx context.Context, partnerID string, valueDate time.Time) (adapters.PayoutStatement, error) {
	day := time.Date(valueDate.Year(), valueDate.Month(), valueDate.Day(), 0, 0, 0, 0, time.UTC)
	date := day.Format(time.DateOnly)
	payouts, err := s.Payouts.ListPayouts(ctx, partnerID, day, day.Add(24*time.Hour))
	if err != nil {
		return adapters.PayoutStatement{}, err
	}
	var lines []adapters.StatementLine
	for _, p := range payouts {
		if p.Status != "PAID" {
			continue
		}
		line := adapters.StatementLine{
			PartnerReference: p.ID, OurReference: p.TransferID, ValueDate: date,
			Amount: adapters.Money{AmountMinorUnits: p.AmountMinorUnits, Currency: p.Currency},
		}
		scenario, forced, err := s.Registry.ActiveScenario(ctx, CapabilityStatement, partnerID, p.TransferID)
		if err != nil {
			return adapters.PayoutStatement{}, err
		}
		switch {
		case forced && scenario == StatementMissing:
			continue
		case forced && scenario == StatementAmountOff:
			line.Amount.AmountMinorUnits += 100
		case forced && scenario == StatementDuplicate:
			dup := line
			dup.PartnerReference += "-dup"
			lines = append(lines, dup)
		}
		lines = append(lines, line)
	}
	if scenario, forced, err := s.Registry.ActiveScenario(ctx, CapabilityStatement, partnerID, "*"); err != nil {
		return adapters.PayoutStatement{}, err
	} else if forced && scenario == StatementUnexpected {
		lines = append(lines, adapters.StatementLine{PartnerReference: "unexpected-" + date, OurReference: "", ValueDate: date,
			Amount: adapters.Money{AmountMinorUnits: 50_000, Currency: "ETB"}})
	}

	var raw bytes.Buffer
	w := csv.NewWriter(&raw)
	_ = w.Write([]string{"partner_reference", "our_reference", "amount_minor_units", "currency", "value_date"})
	for _, l := range lines {
		_ = w.Write([]string{l.PartnerReference, l.OurReference, strconv.FormatInt(l.Amount.AmountMinorUnits, 10), l.Amount.Currency, l.ValueDate})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return adapters.PayoutStatement{}, fmt.Errorf("simulated: render statement: %w", err)
	}
	return adapters.PayoutStatement{Lines: lines, Raw: raw.Bytes(), ContentType: "text/csv", Simulated: true}, nil
}
