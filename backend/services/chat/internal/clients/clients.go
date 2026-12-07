// Package clients adapts the transfers and quotes services to chat's port.
package clients

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/chat/internal/chat"
	"github.com/borderless/backend/services/chat/internal/wire"
)

// Transfers creates the transfer for an approved money request.
type Transfers struct {
	Quotes    quotesv1.QuotesServiceClient
	Transfers transfersv1.TransfersServiceClient
}

var _ chat.Transfers = Transfers{}

// Send implements chat.Transfers: quote, lock, create, as the approver.
func (t Transfers) Send(ctx context.Context, approver, recipientID string, amountEUR int64, purpose, key string) (string, error) {
	ctx, cancel := context.WithTimeout(metadata.AppendToOutgoingContext(ctx, "x-user-id", approver), 20*time.Second)
	defer cancel()
	q, err := t.Quotes.GetQuote(ctx, &quotesv1.GetQuoteRequest{SendAmount: &commonv1.Money{CurrencyCode: "EUR", MinorUnits: amountEUR}})
	if err != nil {
		return "", classify(err)
	}
	if _, err := t.Quotes.LockRate(ctx, &quotesv1.LockRateRequest{QuoteId: q.GetQuoteId()}); err != nil {
		return "", classify(err)
	}
	r, err := t.Transfers.CreateTransfer(ctx, &transfersv1.CreateTransferRequest{IdempotencyKey: key, QuoteId: q.GetQuoteId(), RecipientId: recipientID, Purpose: purpose})
	if err != nil {
		return "", classify(err)
	}
	return r.GetTransfer().GetTransferId(), nil
}

func classify(err error) error {
	switch status.Code(err) {
	case codes.FailedPrecondition, codes.InvalidArgument, codes.NotFound, codes.PermissionDenied, codes.ResourceExhausted:
		msg := strings.ToLower(status.Convert(err).Message())
		reason := "the transfer could not be made"
		switch {
		case strings.Contains(msg, "insufficient") || strings.Contains(msg, "funds"):
			reason = "there is not enough money in your wallet"
		case strings.Contains(msg, "recipient"):
			reason = "that recipient is not available"
		case strings.Contains(msg, "limit"):
			reason = "it would go over your sending limit"
		case strings.Contains(msg, "verif") || strings.Contains(msg, "kyc"):
			reason = "your identity must be verified first"
		}
		return chat.Refused{Reason: reason}
	}
	return fmt.Errorf("transfer attempt: %w", err)
}

// Realtime delivers a stored message to online members through the realtime-gateway.
type Realtime struct {
	Client realtimev1.RealtimeServiceClient
}

var _ chat.Publisher = Realtime{}

// Publish implements chat.Publisher. It is best effort and bounded: a slow
// gateway must never hold up sending a message.
func (r Realtime) Publish(ctx context.Context, recipients []string, m chat.Message) error {
	if len(recipients) == 0 {
		return nil
	}
	payload, err := wire.JSON(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err = r.Client.Publish(ctx, &realtimev1.PublishRequest{UserIds: recipients, EventType: "chat.message", Payload: payload})
	return err
}
