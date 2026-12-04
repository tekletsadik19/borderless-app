// Package clients reads the three records reconciliation compares from
// the services that own them.
package clients

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/reconciliation/internal/recon"
	"github.com/borderless/backend/services/reconciliation/internal/runner"
)

// Sources implements runner.Sources over partner-adapters and the ledger.
type Sources struct {
	Partners partneradaptersv1.PartnerAdaptersServiceClient
	Ledger   ledgerv1.LedgerServiceClient
}

var _ runner.Sources = Sources{}

// Statement implements runner.Sources.
func (s Sources) Statement(ctx context.Context, partnerID string, valueDate time.Time) (runner.Statement, error) {
	res, err := s.Partners.GetPayoutStatement(ctx, &partneradaptersv1.GetPayoutStatementRequest{
		PartnerId: partnerID, ValueDate: valueDate.Format(time.DateOnly),
	})
	if err != nil {
		return runner.Statement{}, fmt.Errorf("fetch statement: %w", err)
	}
	st := runner.Statement{Raw: res.GetRaw(), ContentType: res.GetContentType(), Simulated: res.GetSimulated()}
	for _, l := range res.GetLines() {
		st.Lines = append(st.Lines, recon.StatementLine{
			PartnerReference: l.GetPartnerReference(), OurReference: l.GetOurReference(),
			Amount: recon.Money{Minor: l.GetAmount().GetMinorUnits(), Currency: l.GetAmount().GetCurrencyCode()},
		})
	}
	return st, nil
}

// Instructions implements runner.Sources.
func (s Sources) Instructions(ctx context.Context, partnerID string, from, to time.Time) ([]recon.Instruction, error) {
	res, err := s.Partners.ListPayouts(ctx, &partneradaptersv1.ListPayoutsRequest{PartnerId: partnerID, FromUnix: from.Unix(), ToUnix: to.Unix()})
	if err != nil {
		return nil, fmt.Errorf("list payouts: %w", err)
	}
	out := make([]recon.Instruction, 0, len(res.GetPayouts()))
	for _, p := range res.GetPayouts() {
		out = append(out, recon.Instruction{
			PayoutID: p.GetPayoutId(), TransferID: p.GetTransferId(),
			Amount:    recon.Money{Minor: p.GetAmount().GetMinorUnits(), Currency: p.GetAmount().GetCurrencyCode()},
			Status:    strings.TrimPrefix(p.GetStatus().String(), "PAYOUT_STATUS_"),
			CreatedAt: time.Unix(p.GetCreatedAtUnix(), 0).UTC(),
		})
	}
	return out, nil
}

// payoutCreditSuffix ends the idempotency key of the ledger leg that
// credits the payout partner (see transfers/internal/saga/ledgerplan.go:
// key(transferID, "payout", "partner-credit")).
const payoutCreditSuffix = ":payout:partner-credit"

// Bookings implements runner.Sources: the payout credits on the partner's
// settlement account in the given currency.
func (s Sources) Bookings(ctx context.Context, partnerID, currency string, from, to time.Time) ([]recon.Booking, error) {
	var out []recon.Booking
	token := ""
	for {
		res, err := s.Ledger.ListEntries(ctx, &ledgerv1.ListEntriesRequest{
			OwnerType: "partner", OwnerId: PartnerOwnerID(partnerID), Currency: currency, AccountType: "settlement",
			FromUnix: from.Unix(), ToUnix: to.Unix(), PageToken: token, PageSize: 1000,
		})
		if err != nil {
			return nil, fmt.Errorf("list ledger entries: %w", err)
		}
		for _, e := range res.GetEntries() {
			transfer, ok := strings.CutSuffix(e.GetIdempotencyKey(), payoutCreditSuffix)
			if !ok || e.GetDirection() != ledgerv1.Direction_DIRECTION_CREDIT {
				continue
			}
			out = append(out, recon.Booking{TransferID: transfer, Amount: recon.Money{Minor: e.GetAmountMinorUnits(), Currency: e.GetCurrency()}})
		}
		if token = res.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

// ledgerNamespace and the "borderless:partner:<id>" name must match how
// the transfer saga derives the partner's ledger owner ID
// (transfers/internal/saga/ledgerplan.go deterministicUUID).
var ledgerNamespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")

// PartnerOwnerID is the ledger owner ID of a payout partner.
func PartnerOwnerID(partnerID string) string {
	return uuid.NewSHA1(ledgerNamespace, []byte("borderless:partner:"+partnerID)).String()
}

// Owed implements safeguarding.Required from the ledger: the balances of
// every customer wallet and in-flight account in a currency at endOfDay.
// Savings are excluded: that money sits with the yield partner, not in
// the safeguarding account, and is reported separately.
type Owed struct{ Ledger ledgerv1.LedgerServiceClient }

// Owed implements safeguarding.Required.
func (o Owed) Owed(ctx context.Context, currency string, endOfDay time.Time) (int64, error) {
	res, err := o.Ledger.SumBalances(ctx, &ledgerv1.SumBalancesRequest{
		OwnerType: "user", AccountTypes: []string{"wallet", "suspense"}, AsOfUnix: endOfDay.Unix(),
	})
	if err != nil {
		return 0, fmt.Errorf("sum customer balances: %w", err)
	}
	var total int64
	for _, t := range res.GetTotals() {
		if t.GetCurrency() == currency {
			total += t.GetBalanceMinorUnits()
		}
	}
	return total, nil
}
