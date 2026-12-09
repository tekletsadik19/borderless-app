// Package clients adapts the other services' generated gRPC clients to
// the small interfaces the saga depends on (internal/saga/clients.go),
// so the saga and its tests never import the proto layer.
package clients

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	tfrv1 "github.com/borderless/backend/gen/go/tfr/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/transfers/internal/saga"
	"github.com/borderless/backend/services/transfers/internal/server"
)

func toProto(m saga.Money) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}

func fromProto(m *commonv1.Money) saga.Money {
	return saga.Money{AmountMinorUnits: m.GetMinorUnits(), Currency: m.GetCurrencyCode()}
}

// Quotes implements saga.QuotesClient.
type Quotes struct{ Client quotesv1.QuotesServiceClient }

var _ saga.QuotesClient = Quotes{}

// GetLockedQuote implements saga.QuotesClient.
func (c Quotes) GetLockedQuote(ctx context.Context, quoteID string) (saga.Quote, error) {
	r, err := c.Client.GetLockedQuote(ctx, &quotesv1.GetLockedQuoteRequest{QuoteId: quoteID})
	if err != nil {
		return saga.Quote{}, err
	}
	return saga.Quote{
		ID:           r.GetQuoteId(),
		Send:         fromProto(r.GetSendAmount()),
		Fee:          fromProto(r.GetFee()),
		ExchangeRate: r.GetExchangeRate(),
		Receive:      fromProto(r.GetReceiveAmount()),
	}, nil
}

// Compliance implements saga.ComplianceClient.
type Compliance struct {
	Client compliancev1.ComplianceServiceClient
}

var _ saga.ComplianceClient = Compliance{}

// CheckTransfer implements saga.ComplianceClient.
func (c Compliance) CheckTransfer(ctx context.Context, transferID, userID, deviceID, sessionID string, amount saga.Money, recipientID, recipientName, payeeAccount string) (saga.ComplianceCheck, error) {
	r, err := c.Client.CheckTransfer(ctx, &compliancev1.CheckTransferRequest{
		TransferId: transferID, UserId: userID, Amount: toProto(amount), RecipientId: recipientID, RecipientName: recipientName, PayeeAccount: payeeAccount, DeviceId: deviceID, SessionId: sessionID,
	})
	if err != nil {
		return saga.ComplianceCheck{}, err
	}
	return saga.ComplianceCheck{
		Refused:          r.GetOutcome() == compliancev1.Outcome_OUTCOME_REFUSED,
		RefusalCode:      r.GetRefusalCode(),
		Held:             r.GetOutcome() == compliancev1.Outcome_OUTCOME_HELD,
		HoldID:           r.GetHoldId(),
		Reason:           r.GetPlainLanguageReason(),
		EstimatedClearBy: r.GetEstimatedClearBy(),
	}, nil
}

// GetTravelInformation implements saga.ComplianceClient.
func (c Compliance) GetTravelInformation(ctx context.Context, transferID string) (saga.TravelInformation, error) {
	r, err := c.Client.GetTravelInformation(ctx, &compliancev1.GetTravelInformationRequest{TransferId: transferID})
	if code := status.Code(err); code == codes.NotFound || code == codes.FailedPrecondition {
		return saga.TravelInformation{}, saga.ErrTravelUnavailable
	}
	if err != nil {
		return saga.TravelInformation{}, err
	}
	i := r.GetInformation()
	return saga.TravelInformation{
		Band:      i.GetBand().String(),
		Amount:    saga.Money{AmountMinorUnits: i.GetAmount().GetMinorUnits(), Currency: i.GetAmount().GetCurrencyCode()},
		PayerName: i.GetPayerName(), PayerCustomerID: i.GetPayerCustomerId(), PayerAccount: i.GetPayerAccount(),
		PayerDateOfBirth: i.GetPayerDateOfBirth(), PayerCountry: i.GetPayerCountry(), PayerIdentityVerified: i.GetPayerIdentityVerified(),
		PayeeName: i.GetPayeeName(), PayeeAccount: i.GetPayeeAccount(),
	}, nil
}

// HoldCleared implements saga.ComplianceClient.
func (c Compliance) HoldCleared(ctx context.Context, holdID string) (bool, error) {
	r, err := c.Client.GetHoldStatus(ctx, &compliancev1.GetHoldStatusRequest{HoldId: holdID})
	if err != nil {
		return false, err
	}
	return r.GetOutcome() == compliancev1.Outcome_OUTCOME_APPROVED, nil
}

// Partners implements saga.PartnersClient.
type Partners struct {
	Client partneradaptersv1.PartnerAdaptersServiceClient
}

var _ saga.PartnersClient = Partners{}

// InitiatePayout implements saga.PartnersClient.
func (c Partners) InitiatePayout(ctx context.Context, idempotencyKey, transferID, partnerID, recipientRef string, amount saga.Money, t saga.TravelInformation) (saga.PartnerResult, error) {
	r, err := c.Client.InitiatePayout(ctx, &partneradaptersv1.InitiatePayoutRequest{
		IdempotencyKey: idempotencyKey, TransferId: transferID, PartnerId: partnerID, RecipientRef: recipientRef, Amount: toProto(amount),
		Travel: &tfrv1.TravelInformation{
			TransferId: transferID, Band: tfrv1.Band(tfrv1.Band_value[t.Band]), Amount: toProto(t.Amount),
			PayerName: t.PayerName, PayerCustomerId: t.PayerCustomerID, PayerAccount: t.PayerAccount,
			PayerDateOfBirth: t.PayerDateOfBirth, PayerCountry: t.PayerCountry, PayerIdentityVerified: t.PayerIdentityVerified,
			PayeeName: t.PayeeName, PayeeAccount: t.PayeeAccount,
		},
	})
	if err != nil {
		return saga.PartnerResult{}, err
	}
	return saga.PartnerResult{
		ID:            r.GetPayoutId(),
		Succeeded:     r.GetStatus() == partneradaptersv1.PayoutStatus_PAYOUT_STATUS_PAID,
		FailureCode:   r.GetFailureCode(),
		FailureReason: r.GetFailureReason(),
		Simulated:     r.GetSimulated(),
	}, nil
}

// Ledger implements saga.LedgerClient.
type Ledger struct{ Client ledgerv1.LedgerServiceClient }

var _ saga.LedgerClient = Ledger{}

// EnsureAccount implements saga.LedgerClient.
func (c Ledger) EnsureAccount(ctx context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	r, err := c.Client.EnsureAccount(ctx, &ledgerv1.EnsureAccountRequest{
		OwnerType: ownerType, OwnerId: ownerID, Currency: currency, AccountType: accountType,
	})
	if err != nil {
		return "", err
	}
	return r.GetAccountId(), nil
}

// PostEntries implements saga.LedgerClient.
func (c Ledger) PostEntries(ctx context.Context, transactionID string, entries []saga.LedgerEntry) error {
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
			return fmt.Errorf("%w: %v", saga.ErrLedgerRefused, err)
		}
		return fmt.Errorf("post entries: %w", err)
	}
	return nil
}

// Wallet implements saga.WalletClient over the wallet service's gRPC port,
// which is reachable only inside the cluster and trusts the x-user-id the
// caller sets: the saga acts for the sender it was started for.
type Wallet struct{ Client walletv1.WalletServiceClient }

var _ saga.WalletClient = Wallet{}

func asUser(ctx context.Context, userID string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-user-id", userID)
}

// Hold implements saga.WalletClient.
func (c Wallet) Hold(ctx context.Context, userID, key string, amount saga.Money) (saga.WalletResult, error) {
	r, err := c.Client.Debit(asUser(ctx, userID), &walletv1.DebitRequest{IdempotencyKey: key, Amount: toProto(amount)})
	if err != nil {
		return saga.WalletResult{}, err
	}
	return saga.WalletResult{Settled: r.GetStatus() == walletv1.MoveStatus_MOVE_STATUS_SETTLED, Reason: r.GetFailureReason()}, nil
}

// Release implements saga.WalletClient.
func (c Wallet) Release(ctx context.Context, userID, key string, amount saga.Money) (saga.WalletResult, error) {
	r, err := c.Client.Refund(asUser(ctx, userID), &walletv1.RefundRequest{IdempotencyKey: key, Amount: toProto(amount)})
	if err != nil {
		return saga.WalletResult{}, err
	}
	return saga.WalletResult{Settled: r.GetStatus() == walletv1.MoveStatus_MOVE_STATUS_SETTLED, Reason: r.GetFailureReason()}, nil
}

// Recipients implements server.RecipientResolver against the recipients
// service, calling it as the sender (x-user-id), so it only ever returns
// that sender's own, active recipients.
type Recipients struct {
	Client recipientsv1.RecipientsServiceClient
}

var _ server.RecipientResolver = Recipients{}
var _ server.RecipientVerifier = Recipients{}

var railPartner = map[recipientsv1.PayoutRail]string{
	recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR:    "telebirr",
	recipientsv1.PayoutRail_PAYOUT_RAIL_MPESA:       "mpesa",
	recipientsv1.PayoutRail_PAYOUT_RAIL_KACHA:       "kacha",
	recipientsv1.PayoutRail_PAYOUT_RAIL_YAYA:        "yaya",
	recipientsv1.PayoutRail_PAYOUT_RAIL_BANK:        "bank",
	recipientsv1.PayoutRail_PAYOUT_RAIL_CBE_BIRR:    "cbeBirr",
	recipientsv1.PayoutRail_PAYOUT_RAIL_CASH_PICKUP: "cashPickup",
}

// Resolve implements server.RecipientResolver.
func (c Recipients) Resolve(ctx context.Context, userID, recipientID string) (server.ResolvedRecipient, error) {
	ctx = metadata.AppendToOutgoingContext(ctx, "x-user-id", userID)
	res, err := c.Client.GetRecipient(ctx, &recipientsv1.GetRecipientRequest{RecipientId: recipientID})
	switch status.Code(err) {
	case codes.OK:
	case codes.NotFound, codes.InvalidArgument:
		return server.ResolvedRecipient{}, server.ErrRecipientNotFound
	case codes.Unavailable, codes.DeadlineExceeded:
		return server.ResolvedRecipient{}, server.ErrRecipientsUnavailable
	default:
		return server.ResolvedRecipient{}, fmt.Errorf("resolve recipient: %w", err)
	}
	r := res.GetRecipient()
	partner, ok := railPartner[r.GetRail()]
	if !ok {
		return server.ResolvedRecipient{}, fmt.Errorf("resolve recipient: unknown rail %v", r.GetRail())
	}
	ref := r.GetAccountReference()
	if r.GetBankCode() != "" {
		ref = r.GetBankCode() + "/" + ref // bank accounts are only unique within a bank
	}
	return server.ResolvedRecipient{ID: r.GetRecipientId(), PartnerID: partner, AccountRef: ref, Name: r.GetResolvedName()}, nil
}

// Verify re-checks the saved recipient's current partner name immediately
// before the transfer workflow is started.
func (c Recipients) Verify(ctx context.Context, userID, recipientID string) error {
	ctx = metadata.AppendToOutgoingContext(ctx, "x-user-id", userID)
	_, err := c.Client.VerifyRecipient(ctx, &recipientsv1.VerifyRecipientRequest{RecipientId: recipientID})
	switch status.Code(err) {
	case codes.OK:
		return nil
	case codes.NotFound, codes.InvalidArgument:
		return server.ErrRecipientNotFound
	case codes.Unavailable, codes.DeadlineExceeded:
		return server.ErrRecipientsUnavailable
	default:
		return err
	}
}

// Notifier adapts the notifications service to saga.NotifierClient.
type Notifier struct {
	Client notificationsv1.NotificationsServiceClient
}

var _ saga.NotifierClient = Notifier{}

// Notify implements saga.NotifierClient. kind is the enum name without the KIND_ prefix.
func (n Notifier) Notify(ctx context.Context, eventID, userID, kind string, params map[string]string) error {
	k, ok := notificationsv1.Kind_value["KIND_"+kind]
	if !ok {
		return fmt.Errorf("unknown notification kind %q", kind)
	}
	_, err := n.Client.Notify(ctx, &notificationsv1.NotifyRequest{
		EventId: eventID, UserId: userID, Kind: notificationsv1.Kind(k), Params: params,
	})
	return err
}
