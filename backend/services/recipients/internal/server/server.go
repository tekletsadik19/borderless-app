// Package server is the gRPC surface of recipients/v1. On the mobile
// front it sits behind libs/bearerauth, which sets x-user-id from the
// verified token; every call acts only on that user's recipients.
package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

// DemoUserID is used when a request has no x-user-id and AllowDemoUser is
// set: local development only.
const DemoUserID = "demo-user"

// Server implements recipientsv1.RecipientsServiceServer.
type Server struct {
	recipientsv1.UnimplementedRecipientsServiceServer
	Svc           *recipients.Service
	AllowDemoUser bool
	Logger        *slog.Logger
}

var _ recipientsv1.RecipientsServiceServer = (*Server)(nil)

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

// CheckRecipientName implements recipientsv1.RecipientsServiceServer.
func (s *Server) CheckRecipientName(ctx context.Context, req *recipientsv1.CheckRecipientNameRequest) (*recipientsv1.CheckRecipientNameResponse, error) {
	if _, err := s.userID(ctx); err != nil {
		return nil, err
	}
	name, found, err := s.Svc.CheckName(ctx, fromProtoRail(req.GetRail()), req.GetAccountReference(), req.GetBankCode())
	if err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.CheckRecipientNameResponse{Found: found, ResolvedName: name}, nil
}

// AddRecipient implements recipientsv1.RecipientsServiceServer.
func (s *Server) AddRecipient(ctx context.Context, req *recipientsv1.AddRecipientRequest) (*recipientsv1.AddRecipientResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Add(ctx, uid, fromProtoRail(req.GetRail()), req.GetAccountReference(), req.GetBankCode(), req.GetDisplayName(), req.GetConfirmedResolvedName())
	if err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.AddRecipientResponse{RecipientId: r.ID}, nil
}

// ListRecipients implements recipientsv1.RecipientsServiceServer. A sender
// has at most recipients.MaxPerSender recipients, so one page holds them
// all and next_page_token is always empty.
func (s *Server) ListRecipients(ctx context.Context, _ *recipientsv1.ListRecipientsRequest) (*recipientsv1.ListRecipientsResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.Svc.List(ctx, uid)
	if err != nil {
		return nil, s.toStatus(err)
	}
	out := make([]*recipientsv1.Recipient, len(list))
	for i, r := range list {
		out[i] = toProto(r)
	}
	return &recipientsv1.ListRecipientsResponse{Recipients: out, Page: &commonv1.PageResponse{}}, nil
}

// GetRecipient implements recipientsv1.RecipientsServiceServer.
func (s *Server) GetRecipient(ctx context.Context, req *recipientsv1.GetRecipientRequest) (*recipientsv1.GetRecipientResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Get(ctx, uid, req.GetRecipientId())
	if err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.GetRecipientResponse{Recipient: toProto(r)}, nil
}

// VerifyRecipient re-checks the partner name immediately before payment.
func (s *Server) VerifyRecipient(ctx context.Context, req *recipientsv1.VerifyRecipientRequest) (*recipientsv1.VerifyRecipientResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Verify(ctx, uid, req.GetRecipientId())
	if err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.VerifyRecipientResponse{Recipient: toProto(r)}, nil
}

// RenameRecipient implements recipientsv1.RecipientsServiceServer.
func (s *Server) RenameRecipient(ctx context.Context, req *recipientsv1.RenameRecipientRequest) (*recipientsv1.RenameRecipientResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.Svc.Rename(ctx, uid, req.GetRecipientId(), req.GetDisplayName())
	if err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.RenameRecipientResponse{Recipient: toProto(r)}, nil
}

// RemoveRecipient implements recipientsv1.RecipientsServiceServer.
func (s *Server) RemoveRecipient(ctx context.Context, req *recipientsv1.RemoveRecipientRequest) (*recipientsv1.RemoveRecipientResponse, error) {
	uid, err := s.userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Svc.Remove(ctx, uid, req.GetRecipientId()); err != nil {
		return nil, s.toStatus(err)
	}
	return &recipientsv1.RemoveRecipientResponse{}, nil
}

func (s *Server) toStatus(err error) error {
	switch {
	case errors.Is(err, recipients.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, recipients.ErrNameMismatch):
		return status.Error(codes.FailedPrecondition, "name_mismatch")
	case errors.Is(err, recipients.ErrDuplicate):
		return status.Error(codes.AlreadyExists, "this account is already saved")
	case errors.Is(err, recipients.ErrNotFound):
		return status.Error(codes.NotFound, "recipient not found")
	case errors.Is(err, recipients.ErrLimit):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, recipients.ErrLookupUnavailable):
		return status.Error(codes.Unavailable, "the payout network could not be reached; try again")
	case errors.Is(err, recipients.ErrNotAllowed):
		// Deliberately unspecific: never tell the sender why.
		return status.Error(codes.FailedPrecondition, "recipient_not_allowed")
	case errors.Is(err, recipients.ErrScreeningUnavailable):
		return status.Error(codes.Unavailable, "we couldn't complete our checks on this recipient; try again")
	default:
		if s.Logger != nil {
			s.Logger.Error("recipients: internal error", "error", err)
		}
		return status.Error(codes.Internal, "internal error")
	}
}

var railToProto = map[recipients.Rail]recipientsv1.PayoutRail{
	recipients.RailTelebirr:   recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR,
	recipients.RailMpesa:      recipientsv1.PayoutRail_PAYOUT_RAIL_MPESA,
	recipients.RailKacha:      recipientsv1.PayoutRail_PAYOUT_RAIL_KACHA,
	recipients.RailYaya:       recipientsv1.PayoutRail_PAYOUT_RAIL_YAYA,
	recipients.RailBank:       recipientsv1.PayoutRail_PAYOUT_RAIL_BANK,
	recipients.RailCBEBirr:    recipientsv1.PayoutRail_PAYOUT_RAIL_CBE_BIRR,
	recipients.RailCashPickup: recipientsv1.PayoutRail_PAYOUT_RAIL_CASH_PICKUP,
}

func fromProtoRail(p recipientsv1.PayoutRail) recipients.Rail {
	for r, v := range railToProto {
		if v == p {
			return r
		}
	}
	return recipients.Rail("unspecified") // rejected by NormalizeAccount
}

func toProto(r recipients.Recipient) *recipientsv1.Recipient {
	return &recipientsv1.Recipient{
		RecipientId:      r.ID,
		Rail:             railToProto[r.Rail],
		AccountReference: r.AccountRef,
		BankCode:         r.BankCode,
		DisplayName:      r.DisplayName,
		ResolvedName:     r.ResolvedName,
		CreatedAt:        r.CreatedAt.UTC().Format(time.RFC3339),
	}
}
