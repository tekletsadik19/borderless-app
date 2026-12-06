// Package clients adapts the other services' gRPC clients to the scheduler's
// small interfaces.
package clients

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	notificationsv1 "github.com/borderless/backend/gen/go/notifications/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	"github.com/borderless/backend/services/scheduler/internal/plan"
)

// asUser calls a service as the plan's owner, the way the gateway does.
func asUser(ctx context.Context, user string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-user-id", user)
}

// Executor places an occurrence as a transfer: quote, lock, create.
type Executor struct {
	Quotes    quotesv1.QuotesServiceClient
	Transfers transfersv1.TransfersServiceClient
}

var _ plan.Executor = Executor{}

// Place implements plan.Executor. A business refusal (not enough money, the
// recipient was removed, a limit) is final; anything else is retried.
func (e Executor) Place(ctx context.Context, p plan.Plan, key string) (string, error) {
	ctx, cancel := context.WithTimeout(asUser(ctx, p.UserID), 20*time.Second)
	defer cancel()
	q, err := e.Quotes.GetQuote(ctx, &quotesv1.GetQuoteRequest{SendAmount: &commonv1.Money{CurrencyCode: p.Currency, MinorUnits: p.AmountMinor}})
	if err != nil {
		return "", classify(err)
	}
	if _, err := e.Quotes.LockRate(ctx, &quotesv1.LockRateRequest{QuoteId: q.GetQuoteId()}); err != nil {
		return "", classify(err)
	}
	r, err := e.Transfers.CreateTransfer(ctx, &transfersv1.CreateTransferRequest{
		IdempotencyKey: key, QuoteId: q.GetQuoteId(), RecipientId: p.RecipientID, Purpose: p.Purpose,
	})
	if err != nil {
		return "", classify(err)
	}
	return r.GetTransfer().GetTransferId(), nil
}

func classify(err error) error {
	switch status.Code(err) {
	case codes.FailedPrecondition, codes.InvalidArgument, codes.NotFound, codes.PermissionDenied, codes.ResourceExhausted:
		msg := strings.ToLower(status.Convert(err).Message())
		reason := "it could not be completed"
		switch {
		case strings.Contains(msg, "insufficient") || strings.Contains(msg, "funds"):
			reason = "there was not enough money in your wallet"
		case strings.Contains(msg, "recipient"):
			reason = "the recipient is no longer available"
		case strings.Contains(msg, "limit"):
			reason = "it would go over your sending limit"
		}
		return plan.ErrRefused{Reason: reason}
	}
	return fmt.Errorf("transfer attempt: %w", err)
}

// Notifier pushes through the notifications service.
type Notifier struct {
	Client notificationsv1.NotificationsServiceClient
}

var (
	_ plan.Notifier     = Notifier{}
	_ plan.RateNotifier = Notifier{}
)

// Skipped implements plan.Notifier.
func (n Notifier) Skipped(ctx context.Context, p plan.Plan, scheduledFor time.Time, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := n.Client.Notify(ctx, &notificationsv1.NotifyRequest{
		EventId: plan.OccurrenceKey(p.ID, scheduledFor) + ":skipped", UserId: p.UserID, Kind: notificationsv1.Kind_KIND_RECURRING_SKIPPED,
		Params: map[string]string{"recipient": p.RecipientID, "reason": reason},
	})
	return err
}

// RateReached implements plan.RateNotifier.
func (n Notifier) RateReached(ctx context.Context, a plan.Alert, rate float64) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := n.Client.Notify(ctx, &notificationsv1.NotifyRequest{
		EventId: "rate-alert:" + a.ID, UserId: a.UserID, Kind: notificationsv1.Kind_KIND_RATE_ALERT,
		Params: map[string]string{"pair": "EUR/ETB", "rate": strconv.FormatFloat(rate, 'f', 2, 64)},
	})
	return err
}

// Rates reads the current EUR->ETB rate from a quote for one euro hundred.
type Rates struct {
	Quotes quotesv1.QuotesServiceClient
}

var _ plan.RateSource = Rates{}

// Rate implements plan.RateSource.
func (r Rates) Rate(ctx context.Context) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	q, err := r.Quotes.GetQuote(ctx, &quotesv1.GetQuoteRequest{SendAmount: &commonv1.Money{CurrencyCode: "EUR", MinorUnits: 10000}})
	if err != nil {
		return 0, err
	}
	if q.GetExchangeRate() <= 0 {
		return 0, fmt.Errorf("quote has no rate")
	}
	return q.GetExchangeRate(), nil
}
