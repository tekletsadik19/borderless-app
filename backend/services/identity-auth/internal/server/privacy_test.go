package server

import (
	"context"
	"testing"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type privacyShredderStub struct{ called bool }

func (s *privacyShredderStub) ShredPII(context.Context, string, string) error {
	s.called = true
	return nil
}

func TestPrivacyShredRequiresToken(t *testing.T) {
	shredder := &privacyShredderStub{}
	srv := &Privacy{Shredder: shredder, Token: "secret"}
	_, err := srv.ShredSubject(context.Background(), &privacyv1.ShredSubjectRequest{SubjectId: "user", Reason: "retention"})
	if status.Code(err) != codes.PermissionDenied || shredder.called {
		t.Fatalf("unauthorized shred: code=%v called=%v", status.Code(err), shredder.called)
	}
}

func TestPrivacyAcceptsOnlyMatchingToken(t *testing.T) {
	shredder := &privacyShredderStub{}
	srv := &Privacy{Shredder: shredder, Token: "secret"}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-borderless-pii-shred-token", "secret"))
	if _, err := srv.ShredSubject(ctx, &privacyv1.ShredSubjectRequest{SubjectId: "user", Reason: "retention"}); err != nil {
		t.Fatal(err)
	}
	if !shredder.called {
		t.Fatal("authorized shred did not reach storage")
	}
}
