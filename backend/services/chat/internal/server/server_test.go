package server

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	chatv1 "github.com/borderless/backend/gen/go/chat/v1"
	"github.com/borderless/backend/services/chat/internal/chat"
	"github.com/borderless/backend/services/chat/internal/wire"
)

func TestRequiresUser(t *testing.T) {
	s := &Server{Svc: &chat.Service{}}
	if _, err := s.ListThreads(context.Background(), &chatv1.ListThreadsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("%v", err)
	}
}

func TestMapErr(t *testing.T) {
	cases := map[error]codes.Code{
		chat.ErrNotFound:                 codes.NotFound,
		chat.ErrInvalid:                  codes.InvalidArgument,
		chat.ErrAlreadyDecided:           codes.FailedPrecondition,
		chat.ErrKeyReused:                codes.AlreadyExists,
		chat.Refused{Reason: "no funds"}: codes.FailedPrecondition,
	}
	for err, want := range cases {
		if got := status.Code(mapErr(err)); got != want {
			t.Errorf("%v -> %v, want %v", err, got, want)
		}
	}
}

func TestUploadNeedsAKind(t *testing.T) {
	s := &Server{Svc: &chat.Service{}}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "u"))
	if _, err := s.UploadMedia(ctx, &chatv1.UploadMediaRequest{ThreadId: "t", IdempotencyKey: "k", Data: []byte{1}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("%v", err)
	}
}

func TestToProtoHidesTextOfNonText(t *testing.T) {
	m := wire.ToProto(chat.Message{Kind: chat.BillPhoto, Body: "sha-of-file"})
	if m.GetText() != "" {
		t.Fatal("the file hash leaked into the text field")
	}
}
