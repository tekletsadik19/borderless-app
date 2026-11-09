// Package clients adapts the other services' generated gRPC clients to
// the small ports the savings domain depends on (internal/savings), so
// the domain and its tests never import the proto layer.
package clients

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/services/savings/internal/savings"
)

func toProto(m savings.Money) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}

// Ledger implements savings.Ledger.
type Ledger struct{ Client ledgerv1.LedgerServiceClient }

var _ savings.Ledger = Ledger{}

// EnsureAccount implements savings.Ledger.
func (c Ledger) EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	r, err := c.Client.EnsureAccount(ctx, &ledgerv1.EnsureAccountRequest{
		OwnerType: ownerType, OwnerId: ownerID, Currency: currency, AccountType: accountType,
	})
	if err != nil {
		return "", err
	}
	return r.GetAccountId(), nil
}

// Post implements savings.Ledger.
func (c Ledger) Post(ctx context.Context, transactionID string, entries []savings.LedgerEntry) error {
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
	_, err := c.Client.PostEntries(ctx, req)
	if status.Code(err) == codes.FailedPrecondition {
		return savings.ErrLedgerInsufficientFunds
	}
	return err
}

// Yield implements savings.Yield against partner-adapters.
type Yield struct {
	Client    partneradaptersv1.PartnerAdaptersServiceClient
	PartnerID string
}

var _ savings.Yield = Yield{}

// Deposit implements savings.Yield.
func (c Yield) Deposit(ctx context.Context, key string, amount savings.Money) (savings.YieldResult, error) {
	r, err := c.Client.DepositYield(ctx, &partneradaptersv1.DepositYieldRequest{
		IdempotencyKey: key, PartnerId: c.PartnerID, Amount: toProto(amount),
	})
	if err != nil {
		return savings.YieldResult{}, err
	}
	return savings.YieldResult{
		Settled:       r.GetStatus() == partneradaptersv1.YieldStatus_YIELD_STATUS_SETTLED,
		FailureReason: r.GetFailureReason(),
		Simulated:     r.GetSimulated(),
	}, nil
}

// Redeem implements savings.Yield.
func (c Yield) Redeem(ctx context.Context, key string, amount savings.Money) (savings.YieldResult, error) {
	r, err := c.Client.RedeemYield(ctx, &partneradaptersv1.RedeemYieldRequest{
		IdempotencyKey: key, PartnerId: c.PartnerID, Amount: toProto(amount),
	})
	if err != nil {
		return savings.YieldResult{}, err
	}
	return savings.YieldResult{
		Settled:       r.GetStatus() == partneradaptersv1.YieldStatus_YIELD_STATUS_SETTLED,
		FailureReason: r.GetFailureReason(),
		Simulated:     r.GetSimulated(),
	}, nil
}

// Rate implements savings.Yield.
func (c Yield) Rate(ctx context.Context, currency string) (savings.Rate, error) {
	r, err := c.Client.GetYieldRate(ctx, &partneradaptersv1.GetYieldRateRequest{PartnerId: c.PartnerID, CurrencyCode: currency})
	if err != nil {
		return savings.Rate{}, err
	}
	return savings.Rate{AnnualBasisPoints: r.GetAnnualBasisPoints(), AsOfUnix: r.GetAsOfUnix(), Simulated: r.GetSimulated()}, nil
}

// Balance implements savings.Yield.
func (c Yield) Balance(ctx context.Context, currency string) (int64, error) {
	r, err := c.Client.GetYieldBalance(ctx, &partneradaptersv1.GetYieldBalanceRequest{PartnerId: c.PartnerID, CurrencyCode: currency})
	if err != nil {
		return 0, err
	}
	return r.GetBalance().GetMinorUnits(), nil
}

// Compliance implements savings.Screener.
type Compliance struct {
	Client compliancev1.ComplianceServiceClient
}

var _ savings.Screener = Compliance{}

// Screen implements savings.Screener. The move ID doubles as the
// compliance check's transfer ID, so a retried move re-checks under the
// same ID.
func (c Compliance) Screen(ctx context.Context, userID, moveID string, amount savings.Money) (bool, error) {
	r, err := c.Client.CheckTransfer(ctx, &compliancev1.CheckTransferRequest{TransferId: moveID, UserId: userID, Amount: toProto(amount)})
	if err != nil {
		return false, err
	}
	return r.GetOutcome() == compliancev1.Outcome_OUTCOME_HELD, nil
}

// Identity implements server.Introspector against identity-auth's
// internal TokenIntrospectionService.
type Identity struct {
	Client identityv1.TokenIntrospectionServiceClient
}

// Introspect reports who an access token belongs to, and whether it is
// still valid (not expired, revoked or frozen).
func (c Identity) Introspect(ctx context.Context, accessToken string) (string, bool, error) {
	r, err := c.Client.IntrospectToken(ctx, &identityv1.IntrospectTokenRequest{AccessToken: accessToken})
	if err != nil {
		return "", false, err
	}
	return r.GetUserId(), r.GetActive(), nil
}
