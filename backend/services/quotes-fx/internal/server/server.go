// Package server implements quotesv1.QuotesServiceServer over
// internal/quotes.Service.
package server

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	"github.com/borderless/backend/services/quotes-fx/internal/quotes"
)

// Server implements quotesv1.QuotesServiceServer.
type Server struct {
	quotesv1.UnimplementedQuotesServiceServer

	Quotes *quotes.Service
}

// New returns a Server wrapping the given quotes.Service.
func New(svc *quotes.Service) *Server {
	return &Server{Quotes: svc}
}

var _ quotesv1.QuotesServiceServer = (*Server)(nil)

// GetQuote implements quotesv1.QuotesServiceServer.
func (s *Server) GetQuote(ctx context.Context, req *quotesv1.GetQuoteRequest) (*quotesv1.GetQuoteResponse, error) {
	sendAmount := req.GetSendAmount()
	if sendAmount.GetMinorUnits() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "send_amount must be positive")
	}

	q, err := s.Quotes.GetQuote(ctx, quotes.Money{
		AmountMinorUnits: sendAmount.GetMinorUnits(),
		Currency:         sendAmount.GetCurrencyCode(),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get quote: %v", err)
	}

	return &quotesv1.GetQuoteResponse{
		QuoteId:         q.ID,
		SendAmount:      toProtoMoney(q.SendAmount),
		Fee:             toProtoMoney(q.Fee),
		ExchangeRate:    q.ExchangeRate,
		ReceiveAmount:   toProtoMoney(q.ReceiveAmount),
		ValidForSeconds: int32(time.Until(q.ExpiresAt).Round(time.Second).Seconds()),
	}, nil
}

// LockRate implements quotesv1.QuotesServiceServer.
func (s *Server) LockRate(ctx context.Context, req *quotesv1.LockRateRequest) (*quotesv1.LockRateResponse, error) {
	if req.GetQuoteId() == "" {
		return nil, status.Error(codes.InvalidArgument, "quote_id is required")
	}
	if _, err := uuid.Parse(req.GetQuoteId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "quote_id is not a valid quote ID")
	}

	q, err := s.Quotes.LockRate(ctx, req.GetQuoteId())
	switch {
	case errors.Is(err, quotes.ErrQuoteNotFound):
		return nil, status.Errorf(codes.NotFound, "quote %s not found", req.GetQuoteId())
	case errors.Is(err, quotes.ErrQuoteExpired):
		return nil, status.Errorf(codes.FailedPrecondition, "quote %s has expired — call GetQuote again", req.GetQuoteId())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "lock rate: %v", err)
	}

	return &quotesv1.LockRateResponse{
		QuoteId:          q.ID,
		LockedForSeconds: int32(time.Until(q.ExpiresAt).Round(time.Second).Seconds()),
	}, nil
}

// GetLockedQuote implements quotesv1.QuotesServiceServer.
func (s *Server) GetLockedQuote(ctx context.Context, req *quotesv1.GetLockedQuoteRequest) (*quotesv1.GetLockedQuoteResponse, error) {
	if _, err := uuid.Parse(req.GetQuoteId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "quote_id is not a valid quote ID")
	}

	q, err := s.Quotes.GetLockedQuote(ctx, req.GetQuoteId())
	switch {
	case errors.Is(err, quotes.ErrQuoteNotFound):
		return nil, status.Errorf(codes.NotFound, "quote %s not found", req.GetQuoteId())
	case errors.Is(err, quotes.ErrQuoteNotLocked):
		return nil, status.Errorf(codes.FailedPrecondition, "quote %s has not been locked — call LockRate first", req.GetQuoteId())
	case errors.Is(err, quotes.ErrQuoteExpired):
		return nil, status.Errorf(codes.FailedPrecondition, "quote %s has expired — call GetQuote again", req.GetQuoteId())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "get locked quote: %v", err)
	}

	return &quotesv1.GetLockedQuoteResponse{
		QuoteId:       q.ID,
		SendAmount:    toProtoMoney(q.SendAmount),
		Fee:           toProtoMoney(q.Fee),
		ExchangeRate:  q.ExchangeRate,
		ReceiveAmount: toProtoMoney(q.ReceiveAmount),
	}, nil
}

func toProtoMoney(m quotes.Money) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}
