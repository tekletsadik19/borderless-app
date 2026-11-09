// Package clients adapts the other services' generated gRPC clients to the
// ports the wallet domain depends on (internal/wallet), so the domain and
// its tests never import the proto layer.
package clients

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/wallet/internal/wallet"
)

// Ledger implements wallet.Ledger.
type Ledger struct{ Client ledgerv1.LedgerServiceClient }

var _ wallet.Ledger = Ledger{}

// EnsureAccount implements wallet.Ledger.
func (c Ledger) EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	r, err := c.Client.EnsureAccount(ctx, &ledgerv1.EnsureAccountRequest{OwnerType: ownerType, OwnerId: ownerID, Currency: currency, AccountType: accountType})
	if err != nil {
		return "", err
	}
	return r.GetAccountId(), nil
}

// Post implements wallet.Ledger.
func (c Ledger) Post(ctx context.Context, transactionID string, entries []wallet.LedgerEntry) error {
	req := &ledgerv1.PostEntriesRequest{TransactionId: transactionID}
	for _, e := range entries {
		dir := ledgerv1.Direction_DIRECTION_CREDIT
		if e.Debit {
			dir = ledgerv1.Direction_DIRECTION_DEBIT
		}
		req.Entries = append(req.Entries, &ledgerv1.Entry{
			AccountId: e.AccountID, AmountMinorUnits: e.Amount.AmountMinorUnits, Currency: e.Amount.Currency,
			Direction: dir, IdempotencyKey: e.IdempotencyKey, RequireSufficientFunds: e.RequireSufficientFunds,
		})
	}
	if _, err := c.Client.PostEntries(ctx, req); err != nil {
		if status.Code(err) == codes.FailedPrecondition {
			return wallet.ErrLedgerInsufficientFunds
		}
		return err
	}
	return nil
}

// Balances implements wallet.Ledger.
func (c Ledger) Balances(ctx context.Context, ownerType, ownerID, accountType string) ([]wallet.Money, error) {
	r, err := c.Client.ListBalances(ctx, &ledgerv1.ListBalancesRequest{OwnerType: ownerType, OwnerId: ownerID, AccountType: accountType})
	if err != nil {
		return nil, err
	}
	out := make([]wallet.Money, 0, len(r.GetBalances()))
	for _, b := range r.GetBalances() {
		out = append(out, wallet.Money{Currency: b.GetCurrency(), AmountMinorUnits: b.GetBalanceMinorUnits()})
	}
	return out, nil
}

// PayIn implements wallet.PayIn against partner-adapters.
type PayIn struct {
	Client partneradaptersv1.PartnerAdaptersServiceClient
}

var _ wallet.PayIn = PayIn{}

// Collect implements wallet.PayIn.
func (c PayIn) Collect(ctx context.Context, idempotencyKey, partnerID string, amount wallet.Money) (wallet.PayInResult, error) {
	r, err := c.Client.InitiatePayIn(ctx, &partneradaptersv1.InitiatePayInRequest{
		IdempotencyKey: idempotencyKey,
		TransferId:     idempotencyKey,
		PartnerId:      partnerID,
		Amount:         &commonv1.Money{CurrencyCode: amount.Currency, MinorUnits: amount.AmountMinorUnits},
	})
	if err != nil {
		return wallet.PayInResult{}, err
	}
	switch r.GetStatus() {
	case partneradaptersv1.PayInStatus_PAY_IN_STATUS_SETTLED:
		return wallet.PayInResult{Settled: true, Simulated: r.GetSimulated()}, nil
	case partneradaptersv1.PayInStatus_PAY_IN_STATUS_FAILED:
		reason := r.GetFailureReason()
		if reason == "" {
			reason = wallet.ReasonDeclined
		}
		return wallet.PayInResult{Reason: reason, Simulated: r.GetSimulated()}, nil
	default:
		// Pending: the simulator never returns it; a real partner may. Treat it
		// as not collected so no money is credited before it is really in.
		return wallet.PayInResult{Reason: wallet.ReasonPartnerDown, Simulated: r.GetSimulated()}, nil
	}
}
