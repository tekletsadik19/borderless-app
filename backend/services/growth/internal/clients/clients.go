// Package clients adapts the other services' gRPC clients to growth's ports.
package clients

import (
	"context"

	"google.golang.org/grpc/metadata"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/growth/internal/referral"
)

// KYC implements referral.Verifier against compliance.
type KYC struct {
	Client compliancev1.ComplianceServiceClient
}

var _ referral.Verifier = KYC{}

// Verified implements referral.Verifier.
func (k KYC) Verified(ctx context.Context, user string) (bool, error) {
	r, err := k.Client.GetKycStatus(ctx, &compliancev1.GetKycStatusRequest{UserId: user})
	if err != nil {
		return false, err
	}
	return r.GetState() == kycv1.VerificationState_VERIFICATION_STATE_VERIFIED, nil
}

// Transfers implements referral.Sends against the transfers service, listing
// the person's own transfers as them (x-user-id).
type Transfers struct {
	Client transfersv1.TransfersServiceClient
}

var _ referral.Sends = Transfers{}

// HasCompletedTransfer implements referral.Sends. It reads at most five pages.
func (t Transfers) HasCompletedTransfer(ctx context.Context, user string, minEUR int64) (bool, error) {
	ctx = metadata.AppendToOutgoingContext(ctx, "x-user-id", user)
	token := ""
	for i := 0; i < 5; i++ {
		r, err := t.Client.ListTransfers(ctx, &transfersv1.ListTransfersRequest{Page: &commonv1.PageRequest{PageToken: token}})
		if err != nil {
			return false, err
		}
		for _, tr := range r.GetTransfers() {
			if tr.GetStatus() == transfersv1.Status_STATUS_COMPLETED &&
				tr.GetSendAmount().GetCurrencyCode() == referral.Currency && tr.GetSendAmount().GetMinorUnits() >= minEUR {
				return true, nil
			}
		}
		if token = r.GetPage().GetNextPageToken(); token == "" {
			break
		}
	}
	return false, nil
}

// Ledger implements referral.Ledger.
type Ledger struct{ Client ledgerv1.LedgerServiceClient }

var _ referral.Ledger = Ledger{}

// EnsureAccount implements referral.Ledger.
func (c Ledger) EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	r, err := c.Client.EnsureAccount(ctx, &ledgerv1.EnsureAccountRequest{OwnerType: ownerType, OwnerId: ownerID, Currency: currency, AccountType: accountType})
	if err != nil {
		return "", err
	}
	return r.GetAccountId(), nil
}

// Post implements referral.Ledger.
func (c Ledger) Post(ctx context.Context, txID string, entries []referral.Entry) error {
	req := &ledgerv1.PostEntriesRequest{TransactionId: txID}
	for _, e := range entries {
		dir := ledgerv1.Direction_DIRECTION_CREDIT
		if e.Debit {
			dir = ledgerv1.Direction_DIRECTION_DEBIT
		}
		req.Entries = append(req.Entries, &ledgerv1.Entry{AccountId: e.AccountID, AmountMinorUnits: e.AmountMinor, Currency: referral.Currency, Direction: dir, IdempotencyKey: e.Key})
	}
	_, err := c.Client.PostEntries(ctx, req)
	return err
}
