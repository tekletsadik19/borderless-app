// Package clients adapts the other services' gRPC clients to billpay's ports.
package clients

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/billpay/internal/billpay"
)

func asUser(ctx context.Context, user string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-user-id", user)
}

// Wallet implements billpay.Wallet.
type Wallet struct{ Client walletv1.WalletServiceClient }

var _ billpay.Wallet = Wallet{}

func eur(minor int64) *commonv1.Money { return &commonv1.Money{CurrencyCode: "EUR", MinorUnits: minor} }

// Hold implements billpay.Wallet.
func (c Wallet) Hold(ctx context.Context, user, key string, minor int64) (billpay.WalletResult, error) {
	r, err := c.Client.Debit(asUser(ctx, user), &walletv1.DebitRequest{IdempotencyKey: key, Amount: eur(minor)})
	if err != nil {
		return billpay.WalletResult{}, err
	}
	return billpay.WalletResult{Settled: r.GetStatus() == walletv1.MoveStatus_MOVE_STATUS_SETTLED, Reason: r.GetFailureReason()}, nil
}

// Release implements billpay.Wallet.
func (c Wallet) Release(ctx context.Context, user, key string, minor int64) (billpay.WalletResult, error) {
	r, err := c.Client.Refund(asUser(ctx, user), &walletv1.RefundRequest{IdempotencyKey: key, Amount: eur(minor)})
	if err != nil {
		return billpay.WalletResult{}, err
	}
	return billpay.WalletResult{Settled: r.GetStatus() == walletv1.MoveStatus_MOVE_STATUS_SETTLED, Reason: r.GetFailureReason()}, nil
}

// Ledger implements billpay.Ledger.
type Ledger struct{ Client ledgerv1.LedgerServiceClient }

var _ billpay.Ledger = Ledger{}

// EnsureAccount implements billpay.Ledger.
func (c Ledger) EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	r, err := c.Client.EnsureAccount(ctx, &ledgerv1.EnsureAccountRequest{OwnerType: ownerType, OwnerId: ownerID, Currency: currency, AccountType: accountType})
	if err != nil {
		return "", err
	}
	return r.GetAccountId(), nil
}

// Post implements billpay.Ledger.
func (c Ledger) Post(ctx context.Context, txID string, entries []billpay.Entry) error {
	req := &ledgerv1.PostEntriesRequest{TransactionId: txID}
	for _, e := range entries {
		dir := ledgerv1.Direction_DIRECTION_CREDIT
		if e.Debit {
			dir = ledgerv1.Direction_DIRECTION_DEBIT
		}
		req.Entries = append(req.Entries, &ledgerv1.Entry{
			AccountId: e.AccountID, AmountMinorUnits: e.AmountMinor, Currency: "EUR", Direction: dir,
			IdempotencyKey: e.Key, RequireSufficientFunds: e.RequireSufficientFunds,
		})
	}
	_, err := c.Client.PostEntries(ctx, req)
	if status.Code(err) == codes.FailedPrecondition {
		return fmt.Errorf("ledger refused the posting: %w", err)
	}
	return err
}

// Rates reads ETB per EUR from quotes-fx.
type Rates struct{ Quotes quotesv1.QuotesServiceClient }

var _ billpay.Rates = Rates{}

// Rate implements billpay.Rates.
func (r Rates) Rate(ctx context.Context) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	q, err := r.Quotes.GetQuote(ctx, &quotesv1.GetQuoteRequest{SendAmount: eur(10000)})
	if err != nil {
		return 0, err
	}
	if q.GetExchangeRate() <= 0 {
		return 0, fmt.Errorf("quote has no rate")
	}
	return q.GetExchangeRate(), nil
}
