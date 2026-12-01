package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/borderless/backend/services/wallet/internal/wallet"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestUserID(t *testing.T) {
	s := New(nil, false, quiet())
	with := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "u-1"))
	if uid, err := s.userID(with); err != nil || uid != "u-1" {
		t.Fatalf("userID = %q, %v", uid, err)
	}
	if _, err := s.userID(context.Background()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("a request with no user must be Unauthenticated, got %v", err)
	}
	demo := New(nil, true, quiet())
	if uid, err := demo.userID(context.Background()); err != nil || uid != DemoUserID {
		t.Fatalf("demo userID = %q, %v", uid, err)
	}
}

func TestMapErr(t *testing.T) {
	s := New(nil, false, quiet())
	for name, c := range map[string]struct {
		err  error
		code codes.Code
	}{
		"invalid":    {fmt.Errorf("%w: amount out of range", wallet.ErrInvalid), codes.InvalidArgument},
		"key reused": {wallet.ErrKeyReused, codes.FailedPrecondition},
		"deadline":   {context.DeadlineExceeded, codes.Unavailable},
		"unknown":    {errors.New("pq: connection refused at 10.0.0.5:5432"), codes.Unavailable},
	} {
		if got := status.Code(s.mapErr(c.err)); got != c.code {
			t.Errorf("%s: code = %v, want %v", name, got, c.code)
		}
	}
}

func TestMapErr_DoesNotLeakInternalDetail(t *testing.T) {
	s := New(nil, false, quiet())
	msg := status.Convert(s.mapErr(errors.New("pq: password authentication failed for user borderless"))).Message()
	if strings.Contains(msg, "pq") || strings.Contains(msg, "password") {
		t.Fatalf("an internal error leaked detail to the caller: %q", msg)
	}
}
