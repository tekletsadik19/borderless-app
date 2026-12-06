package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
)

// Admin implements identityadminv1.AccountAdminServiceServer: staff
// actions on an account by user ID, for the back office. It is registered
// on the internal gRPC port only, never on the public Connect front; the
// back office authenticates and authorises the staff member, applies
// maker-checker and writes the audit record before calling it.
type Admin struct {
	identityadminv1.UnimplementedAccountAdminServiceServer
	Auth   AdminAuth
	Logger *slog.Logger
}

// AdminAuth is the part of auth.Service Admin uses.
type AdminAuth interface {
	Account(ctx context.Context, userID string) (auth.AccountSummary, error)
	AdminFreeze(ctx context.Context, userID string) error
	Unfreeze(ctx context.Context, userID string) error
}

var _ identityadminv1.AccountAdminServiceServer = (*Admin)(nil)

func (a *Admin) mapErr(err error) error {
	if errors.Is(err, auth.ErrNotFound) {
		return status.Error(codes.NotFound, "account not found")
	}
	a.Logger.Error("account admin: internal error", "error", err)
	return status.Error(codes.Internal, "internal error")
}

func validUserID(id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return status.Error(codes.InvalidArgument, "user_id must be a UUID")
	}
	return nil
}

func accountStatus(s string) identityadminv1.AccountStatus {
	switch s {
	case auth.StatusActive:
		return identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE
	case auth.StatusFrozen:
		return identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN
	}
	return identityadminv1.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED
}

// GetAccount implements identityadminv1.AccountAdminServiceServer.
func (a *Admin) GetAccount(ctx context.Context, req *identityadminv1.GetAccountRequest) (*identityadminv1.GetAccountResponse, error) {
	if err := validUserID(req.GetUserId()); err != nil {
		return nil, err
	}
	acc, err := a.Auth.Account(ctx, req.GetUserId())
	if err != nil {
		return nil, a.mapErr(err)
	}
	out := &identityadminv1.GetAccountResponse{
		UserId: acc.User.ID, Identifier: acc.User.Identifier, Status: accountStatus(acc.User.Status),
		PreferredLanguage: commonv1.Language(acc.User.Language),
		ActiveDevices:     int32(acc.ActiveDevices), // #nosec G115 -- a handful of devices
	}
	if acc.User.LockedUntil != nil && acc.User.LockedUntil.After(time.Now()) {
		out.PinLockedUntil = acc.User.LockedUntil.UTC().Format(time.RFC3339)
	}
	return out, nil
}

// AdminFreezeAccount implements identityadminv1.AccountAdminServiceServer.
func (a *Admin) AdminFreezeAccount(ctx context.Context, req *identityadminv1.AdminFreezeAccountRequest) (*identityadminv1.AdminFreezeAccountResponse, error) {
	if err := validUserID(req.GetUserId()); err != nil {
		return nil, err
	}
	if err := a.Auth.AdminFreeze(ctx, req.GetUserId()); err != nil {
		return nil, a.mapErr(err)
	}
	a.Logger.Warn("account frozen by staff", "user_id", req.GetUserId(), "actor", req.GetActor(), "request_id", req.GetRequestId())
	return &identityadminv1.AdminFreezeAccountResponse{Status: identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN}, nil
}

// AdminUnfreezeAccount implements identityadminv1.AccountAdminServiceServer.
func (a *Admin) AdminUnfreezeAccount(ctx context.Context, req *identityadminv1.AdminUnfreezeAccountRequest) (*identityadminv1.AdminUnfreezeAccountResponse, error) {
	if err := validUserID(req.GetUserId()); err != nil {
		return nil, err
	}
	if err := a.Auth.Unfreeze(ctx, req.GetUserId()); err != nil {
		return nil, a.mapErr(err)
	}
	a.Logger.Warn("account unfrozen by staff", "user_id", req.GetUserId(), "actor", req.GetActor(), "request_id", req.GetRequestId())
	return &identityadminv1.AdminUnfreezeAccountResponse{Status: identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE}, nil
}
