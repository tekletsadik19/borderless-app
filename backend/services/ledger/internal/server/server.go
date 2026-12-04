// Package server implements ledgerv1.LedgerServiceServer over
// internal/ledger.Ledger.
package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "github.com/borderless/backend/gen/go/ledger/v1"
	"github.com/borderless/backend/services/ledger/internal/ledger"
	"github.com/borderless/backend/services/ledger/internal/postgres"
)

// Server implements ledgerv1.LedgerServiceServer.
type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer

	Ledger *ledger.Ledger
	// Entries serves ListEntries (read-only). Nil means Unimplemented.
	Entries EntryLister
}

// EntryLister lists one account's posted entries and sums balances
// (postgres.Repository): the ledger's read-only reporting queries.
type EntryLister interface {
	ListEntries(ctx context.Context, f postgres.EntryFilter) ([]postgres.EntryRecord, string, error)
	SumBalances(ctx context.Context, ownerType string, accountTypes []string, asOf time.Time) ([]postgres.BalanceTotal, error)
}

// New returns a Server wrapping the given Ledger.
func New(l *ledger.Ledger) *Server {
	return &Server{Ledger: l}
}

var _ ledgerv1.LedgerServiceServer = (*Server)(nil)

// EnsureAccount implements ledgerv1.LedgerServiceServer.
func (s *Server) EnsureAccount(ctx context.Context, req *ledgerv1.EnsureAccountRequest) (*ledgerv1.EnsureAccountResponse, error) {
	if _, err := uuid.Parse(req.GetOwnerId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "owner_id must be a UUID")
	}
	if req.GetCurrency() == "" {
		return nil, status.Error(codes.InvalidArgument, "currency is required")
	}

	id, err := s.Ledger.EnsureAccount(ctx, ledger.Account{
		ID:          uuid.NewString(),
		OwnerType:   ledger.OwnerType(req.GetOwnerType()),
		OwnerID:     req.GetOwnerId(),
		Currency:    req.GetCurrency(),
		AccountType: ledger.AccountType(req.GetAccountType()),
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "ensure account: %v", err)
	}
	return &ledgerv1.EnsureAccountResponse{AccountId: id}, nil
}

// PostEntries implements ledgerv1.LedgerServiceServer.
func (s *Server) PostEntries(ctx context.Context, req *ledgerv1.PostEntriesRequest) (*ledgerv1.PostEntriesResponse, error) {
	if _, err := uuid.Parse(req.GetTransactionId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "transaction_id must be a UUID")
	}

	entries := make([]ledger.Entry, 0, len(req.GetEntries()))
	for _, e := range req.GetEntries() {
		dir, ok := toDirection(e.GetDirection())
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "entry direction is required")
		}
		entries = append(entries, ledger.Entry{
			ID:               uuid.NewString(),
			TransactionID:    req.GetTransactionId(),
			AccountID:        e.GetAccountId(),
			AmountMinorUnits: e.GetAmountMinorUnits(),
			Currency:         e.GetCurrency(),
			Direction:        dir,
			IdempotencyKey:   e.GetIdempotencyKey(),

			RequireSufficientFunds: e.GetRequireSufficientFunds(),
		})
	}

	err := s.Ledger.Post(ctx, entries)
	switch {
	case errors.Is(err, ledger.ErrUnbalancedTransaction), errors.Is(err, ledger.ErrNoEntries), errors.Is(err, ledger.ErrInvalidEntry):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ledger.ErrInsufficientFunds):
		return nil, status.Error(codes.FailedPrecondition, ledger.ErrInsufficientFunds.Error())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "post entries: %v", err)
	}
	return &ledgerv1.PostEntriesResponse{}, nil
}

// ListBalances implements ledgerv1.LedgerServiceServer.
func (s *Server) ListBalances(ctx context.Context, req *ledgerv1.ListBalancesRequest) (*ledgerv1.ListBalancesResponse, error) {
	if _, err := uuid.Parse(req.GetOwnerId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "owner_id must be a UUID")
	}
	if req.GetOwnerType() == "" || req.GetAccountType() == "" {
		return nil, status.Error(codes.InvalidArgument, "owner_type and account_type are required")
	}
	balances, err := s.Ledger.ListBalances(ctx, ledger.OwnerType(req.GetOwnerType()), req.GetOwnerId(), ledger.AccountType(req.GetAccountType()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list balances: %v", err)
	}
	out := make([]*ledgerv1.AccountBalance, 0, len(balances))
	for _, b := range balances {
		out = append(out, &ledgerv1.AccountBalance{Currency: b.Currency, BalanceMinorUnits: b.BalanceMinorUnits})
	}
	return &ledgerv1.ListBalancesResponse{Balances: out}, nil
}

func toDirection(d ledgerv1.Direction) (ledger.Direction, bool) {
	switch d {
	case ledgerv1.Direction_DIRECTION_DEBIT:
		return ledger.Debit, true
	case ledgerv1.Direction_DIRECTION_CREDIT:
		return ledger.Credit, true
	default:
		return "", false
	}
}

// ListEntries implements ledgerv1.LedgerServiceServer.
func (s *Server) ListEntries(ctx context.Context, req *ledgerv1.ListEntriesRequest) (*ledgerv1.ListEntriesResponse, error) {
	if s.Entries == nil {
		return nil, status.Error(codes.Unimplemented, "ListEntries is not configured")
	}
	if _, err := uuid.Parse(req.GetOwnerId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "owner_id must be a UUID")
	}
	if req.GetOwnerType() == "" || req.GetAccountType() == "" || req.GetCurrency() == "" {
		return nil, status.Error(codes.InvalidArgument, "owner_type, currency and account_type are required")
	}
	if req.GetToUnix() <= req.GetFromUnix() {
		return nil, status.Error(codes.InvalidArgument, "to_unix must be after from_unix")
	}
	entries, next, err := s.Entries.ListEntries(ctx, postgres.EntryFilter{
		OwnerType: req.GetOwnerType(), OwnerID: req.GetOwnerId(), Currency: req.GetCurrency(), AccountType: req.GetAccountType(),
		From: time.Unix(req.GetFromUnix(), 0).UTC(), To: time.Unix(req.GetToUnix(), 0).UTC(),
		PageToken: req.GetPageToken(), PageSize: int(req.GetPageSize()),
	})
	if err != nil {
		if strings.Contains(err.Error(), "bad page token") {
			return nil, status.Error(codes.InvalidArgument, "bad page_token")
		}
		return nil, status.Errorf(codes.Internal, "list entries: %v", err)
	}
	out := make([]*ledgerv1.LedgerEntryRecord, len(entries))
	for i, e := range entries {
		dir := ledgerv1.Direction_DIRECTION_CREDIT
		if e.Direction == string(ledger.Debit) {
			dir = ledgerv1.Direction_DIRECTION_DEBIT
		}
		out[i] = &ledgerv1.LedgerEntryRecord{
			EntryId: e.ID, TransactionId: e.TransactionID, IdempotencyKey: e.IdempotencyKey, Direction: dir,
			AmountMinorUnits: e.Amount, Currency: e.Currency, CreatedAtUnix: e.CreatedAt.Unix(),
		}
	}
	return &ledgerv1.ListEntriesResponse{Entries: out, NextPageToken: next}, nil
}

// SumBalances implements ledgerv1.LedgerServiceServer.
func (s *Server) SumBalances(ctx context.Context, req *ledgerv1.SumBalancesRequest) (*ledgerv1.SumBalancesResponse, error) {
	if s.Entries == nil {
		return nil, status.Error(codes.Unimplemented, "SumBalances is not configured")
	}
	if req.GetOwnerType() == "" || req.GetAsOfUnix() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "owner_type and as_of_unix are required")
	}
	totals, err := s.Entries.SumBalances(ctx, req.GetOwnerType(), req.GetAccountTypes(), time.Unix(req.GetAsOfUnix(), 0).UTC())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "sum balances: %v", err)
	}
	out := make([]*ledgerv1.BalanceTotal, len(totals))
	for i, t := range totals {
		out[i] = &ledgerv1.BalanceTotal{Currency: t.Currency, AccountType: t.AccountType, BalanceMinorUnits: t.Balance, AccountCount: t.AccountCount}
	}
	return &ledgerv1.SumBalancesResponse{Totals: out}, nil
}
