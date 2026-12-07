package clients

import (
	"context"
	"testing"

	"google.golang.org/grpc"

	realtimev1 "github.com/borderless/backend/gen/go/realtime/v1"
	"github.com/borderless/backend/services/chat/internal/chat"
)

type fakeRT struct{ got *realtimev1.PublishRequest }

func (f *fakeRT) Publish(_ context.Context, r *realtimev1.PublishRequest, _ ...grpc.CallOption) (*realtimev1.PublishResponse, error) {
	f.got = r
	return &realtimev1.PublishResponse{}, nil
}

func TestRealtimePublish(t *testing.T) {
	f := &fakeRT{}
	r := Realtime{Client: f}
	if err := r.Publish(context.Background(), nil, chat.Message{}); err != nil || f.got != nil {
		t.Fatal("published to nobody")
	}
	if err := r.Publish(context.Background(), []string{"yonas"}, chat.Message{ID: "m", Kind: chat.Text, Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	if f.got.GetEventType() != "chat.message" || f.got.GetUserIds()[0] != "yonas" || len(f.got.GetPayload()) == 0 {
		t.Fatalf("%+v", f.got)
	}
}
