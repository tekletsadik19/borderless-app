package server

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	growthv1 "github.com/borderless/backend/gen/go/growth/v1"
	"github.com/borderless/backend/services/growth/internal/referral"
)

type noKYC struct{}

func (noKYC) Verified(context.Context, string) (bool, error) { return false, nil }

func TestRequiresUser(t *testing.T) {
	s := &Server{Svc: &referral.Service{}}
	if _, err := s.GetReferralCode(context.Background(), &growthv1.GetReferralCodeRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("%v", err)
	}
}

func TestUnverifiedUserGetsNoCode(t *testing.T) {
	s := &Server{Svc: &referral.Service{Store: nil, KYC: noKYC{}, Now: time.Now, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.Svc.Store = emptyStore{}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "u"))
	if _, err := s.GetReferralCode(ctx, &growthv1.GetReferralCodeRequest{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("%v", err)
	}
}

type emptyStore struct{ referral.Store }

func (emptyStore) CodeOf(context.Context, string) (string, bool, error) { return "", false, nil }
