// Package server implements walletv1.WalletServiceServer over the wallet
// domain service.
package server

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
	"github.com/borderless/backend/services/wallet/internal/wallet"
)

// DemoUserID is the user used when a request carries no x-user-id AND
// AllowDemoUser is set: local development only.
const DemoUserID = "demo-user"

// Server implements walletv1.WalletServiceServer.
type Server struct {
	walletv1.UnimplementedWalletServiceServer

	Svc           *wallet.Service
	AllowDemoUser bool
	Logger        *slog.Logger
}

// New returns a Server. logger may be nil.
func New(svc *wallet.Service, allowDemoUser bool, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{Svc: svc, AllowDemoUser: allowDemoUser, Logger: logger}
}

var _ walletv1.WalletServiceServer = (*Server)(nil)

func (s *Server) userID(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && v[0] != "" {
			return v[0], nil
		}
	}
	if s.AllowDemoUser {
		return DemoUserID, nil
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

func toMoney(m wallet.Money) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: m.Currency, MinorUnits: m.AmountMinorUnits}
}

func fromMoney(m *commonv1.Money) wallet.Money {
	return wallet.Money{Currency: m.GetCurrencyCode(), AmountMinorUnits: m.GetMinorUnits()}
}

func status2(r wallet.Result) walletv1.MoveStatus {
	if r.Settled {
		return walletv1.MoveStatus_MOVE_STATUS_SETTLED
	}
	return walletv1.MoveStatus_MOVE_STATUS_FAILED
}

// mapErr turns domain errors into coarse gRPC statuses. Anything unknown is
// logged here and returned as an opaque Unavailable/Internal: callers and
// logs must never learn partner or database detail from a response.
func (s *Server) mapErr(err error) error {
	switch {
	case errors.Is(err, wallet.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, wallet.ErrKeyReused):
		return status.Error(codes.FailedPrecondition, "this idempotency key was already used for a different request")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.Error(codes.Unavailable, "try again")
	default:
		s.Logger.Error("wallet request failed", "error", err)
		return status.Error(codes.Unavailable, "the wallet is unavailable, try again")
	}
}

// GetBalances implements walletv1.WalletServiceServer.
func (s *Server) GetBalances(ctx context.Context, _ *walletv1.GetBalancesRequest) (*walletv1.GetBalancesResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	balances, err := s.Svc.Balances(ctx, uid)
	if err != nil {
		return nil, s.mapErr(err)
	}
	out := &walletv1.GetBalancesResponse{Simulated: true}
	for _, b := range balances {
		out.Balances = append(out.Balances, toMoney(b))
	}
	return out, nil
}

// ListEntries implements walletv1.WalletServiceServer.
func (s *Server) ListEntries(ctx context.Context, req *walletv1.ListEntriesRequest) (*walletv1.ListEntriesResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := s.Svc.History(ctx, uid, int(req.GetLimit()))
	if err != nil {
		return nil, s.mapErr(err)
	}
	out := &walletv1.ListEntriesResponse{}
	for _, e := range entries {
		we := &walletv1.WalletEntry{Id: e.Reference, Money: toMoney(e.Money), CreatedAtUnix: e.CreatedAt.Unix()}
		switch e.Kind {
		case wallet.KindTopUp:
			we.Kind = walletv1.EntryKind_ENTRY_KIND_TOP_UP
			we.Method = toProtoMethod(e.Method)
		case wallet.KindRefund:
			we.Kind = walletv1.EntryKind_ENTRY_KIND_REFUND
		case wallet.KindConversion:
			we.Kind = walletv1.EntryKind_ENTRY_KIND_CONVERSION
			we.CounterMoney = toMoney(e.Counter)
		default:
			continue
		}
		out.Entries = append(out.Entries, we)
	}
	return out, nil
}

// TopUp implements walletv1.WalletServiceServer.
func (s *Server) TopUp(ctx context.Context, req *walletv1.TopUpRequest) (*walletv1.TopUpResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	var method wallet.Method
	switch req.GetMethod() {
	case walletv1.TopUpMethod_TOP_UP_METHOD_BANK:
		method = wallet.MethodBank
	case walletv1.TopUpMethod_TOP_UP_METHOD_CARD:
		method = wallet.MethodCard
	}
	r, err := s.Svc.TopUp(ctx, uid, req.GetIdempotencyKey(), method, fromMoney(req.GetAmount()))
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &walletv1.TopUpResponse{
		Status: status2(r), FailureReason: r.Reason, Balance: toMoney(r.Balance), Charged: toMoney(r.Charged), Simulated: r.Simulated,
	}, nil
}

// Debit implements walletv1.WalletServiceServer.
func (s *Server) Debit(ctx context.Context, req *walletv1.DebitRequest) (*walletv1.DebitResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Debit(ctx, uid, req.GetIdempotencyKey(), fromMoney(req.GetAmount()))
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &walletv1.DebitResponse{Status: status2(r), FailureReason: r.Reason, Balance: toMoney(r.Balance)}, nil
}

// Refund implements walletv1.WalletServiceServer.
func (s *Server) Refund(ctx context.Context, req *walletv1.RefundRequest) (*walletv1.RefundResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Refund(ctx, uid, req.GetIdempotencyKey(), fromMoney(req.GetAmount()))
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &walletv1.RefundResponse{Status: status2(r), FailureReason: r.Reason, Balance: toMoney(r.Balance)}, nil
}

// Convert implements walletv1.WalletServiceServer.
func (s *Server) Convert(ctx context.Context, req *walletv1.ConvertRequest) (*walletv1.ConvertResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Convert(ctx, uid, req.GetIdempotencyKey(), fromMoney(req.GetFrom()), fromMoney(req.GetTo()))
	if err != nil {
		return nil, s.mapErr(err)
	}
	return &walletv1.ConvertResponse{Status: status2(r), FailureReason: r.Reason, FromBalance: toMoney(r.Balance), ToBalance: toMoney(r.Balance2)}, nil
}

func toProtoMethod(m wallet.Method) walletv1.TopUpMethod {
	switch m {
	case wallet.MethodBank:
		return walletv1.TopUpMethod_TOP_UP_METHOD_BANK
	case wallet.MethodCard:
		return walletv1.TopUpMethod_TOP_UP_METHOD_CARD
	default:
		return walletv1.TopUpMethod_TOP_UP_METHOD_UNSPECIFIED
	}
}
