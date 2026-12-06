package server

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	identityadminv1 "github.com/borderless/backend/gen/go/identityadmin/v1"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
)

const uid = "0193a5b2-7c1d-7e6f-8a9b-0c1d2e3f4a5b"

type fakeAdminAuth struct {
	status string
	err    error
	calls  []string
}

func (f *fakeAdminAuth) Account(_ context.Context, id string) (auth.AccountSummary, error) {
	if f.err != nil {
		return auth.AccountSummary{}, f.err
	}
	until := time.Now().Add(time.Hour)
	return auth.AccountSummary{User: auth.User{ID: id, Identifier: "+491511234567", Status: f.status, Language: 2, LockedUntil: &until}, ActiveDevices: 2}, nil
}

func (f *fakeAdminAuth) AdminFreeze(_ context.Context, id string) error {
	f.calls = append(f.calls, "freeze:"+id)
	return f.err
}

func (f *fakeAdminAuth) Unfreeze(_ context.Context, id string) error {
	f.calls = append(f.calls, "unfreeze:"+id)
	return f.err
}

func TestAdmin_GetFreezeUnfreeze(t *testing.T) {
	f := &fakeAdminAuth{status: auth.StatusFrozen}
	a := &Admin{Auth: f, Logger: slog.New(slog.DiscardHandler)}
	ctx := context.Background()
	got, err := a.GetAccount(ctx, &identityadminv1.GetAccountRequest{UserId: uid})
	if err != nil || got.GetStatus() != identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN || got.GetActiveDevices() != 2 || got.GetPinLockedUntil() == "" {
		t.Fatalf("%v %v", got, err)
	}
	if r, err := a.AdminFreezeAccount(ctx, &identityadminv1.AdminFreezeAccountRequest{UserId: uid, Actor: "s@b.example"}); err != nil || r.GetStatus() != identityadminv1.AccountStatus_ACCOUNT_STATUS_FROZEN {
		t.Fatalf("%v %v", r, err)
	}
	if r, err := a.AdminUnfreezeAccount(ctx, &identityadminv1.AdminUnfreezeAccountRequest{UserId: uid}); err != nil || r.GetStatus() != identityadminv1.AccountStatus_ACCOUNT_STATUS_ACTIVE {
		t.Fatalf("%v %v", r, err)
	}
	if len(f.calls) != 2 || f.calls[0] != "freeze:"+uid || f.calls[1] != "unfreeze:"+uid {
		t.Fatalf("%v", f.calls)
	}
}

func TestAdmin_Errors(t *testing.T) {
	ctx := context.Background()
	a := &Admin{Auth: &fakeAdminAuth{}, Logger: slog.New(slog.DiscardHandler)}
	if _, err := a.AdminUnfreezeAccount(ctx, &identityadminv1.AdminUnfreezeAccountRequest{UserId: "not-a-uuid"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("bad id: %v", err)
	}
	a.Auth = &fakeAdminAuth{err: auth.ErrNotFound}
	if _, err := a.GetAccount(ctx, &identityadminv1.GetAccountRequest{UserId: uid}); status.Code(err) != codes.NotFound {
		t.Fatalf("missing: %v", err)
	}
	a.Auth = &fakeAdminAuth{err: errors.New("db down")}
	if _, err := a.AdminFreezeAccount(ctx, &identityadminv1.AdminFreezeAccountRequest{UserId: uid}); status.Code(err) != codes.Internal {
		t.Fatalf("internal: %v", err)
	}
}
