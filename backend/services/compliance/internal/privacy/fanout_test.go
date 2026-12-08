package privacy

import (
	"context"
	"errors"
	"testing"

	privacyv1 "github.com/borderless/backend/gen/go/privacy/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type fakeShredder struct {
	calls []string
	err   error
}

func (f *fakeShredder) Shred(_ context.Context, subjectID, reason string) error {
	f.calls = append(f.calls, subjectID+":"+reason)
	return f.err
}

type fakePrivacyClient struct {
	calls  []*privacyv1.ShredSubjectRequest
	tokens []string
	err    error
}

func (f *fakePrivacyClient) ShredSubject(ctx context.Context, req *privacyv1.ShredSubjectRequest, _ ...grpc.CallOption) (*privacyv1.ShredSubjectResponse, error) {
	f.calls = append(f.calls, req)
	if md, ok := metadata.FromOutgoingContext(ctx); ok && len(md.Get("x-borderless-pii-shred-token")) == 1 {
		f.tokens = append(f.tokens, md.Get("x-borderless-pii-shred-token")[0])
	}
	if f.err != nil {
		return nil, f.err
	}
	return &privacyv1.ShredSubjectResponse{}, nil
}

func TestRemoteShredderFansOutAfterLocalShred(t *testing.T) {
	local := &fakeShredder{}
	identity := &fakePrivacyClient{}
	recipients := &fakePrivacyClient{}
	notifications := &fakePrivacyClient{}
	shredder := NewRemoteShredder(local,
		RemoteTarget{Client: identity, Token: "identity-token"},
		RemoteTarget{Client: recipients, Token: "recipients-token"},
		RemoteTarget{Client: notifications, Token: "notifications-token"})

	if err := shredder.Shred(context.Background(), "user-1", "retention ended"); err != nil {
		t.Fatal(err)
	}
	if got := local.calls; len(got) != 1 || got[0] != "user-1:retention ended" {
		t.Fatalf("local calls = %#v", got)
	}
	for name, client := range map[string]*fakePrivacyClient{"identity": identity, "recipients": recipients, "notifications": notifications} {
		if len(client.calls) != 1 || client.calls[0].GetSubjectId() != "user-1" || client.calls[0].GetReason() != "retention ended" {
			t.Fatalf("%s calls = %#v", name, client.calls)
		}
	}
	if identity.tokens[0] != "identity-token" || recipients.tokens[0] != "recipients-token" || notifications.tokens[0] != "notifications-token" {
		t.Fatalf("tokens = %q, %q, %q", identity.tokens, recipients.tokens, notifications.tokens)
	}
}

func TestRemoteShredderStopsOnLocalFailure(t *testing.T) {
	local := &fakeShredder{err: errors.New("local unavailable")}
	remote := &fakePrivacyClient{}
	if err := NewRemoteShredder(local, RemoteTarget{Client: remote, Token: "token"}).Shred(context.Background(), "user-1", "reason"); err == nil {
		t.Fatal("local failure must stop the fan-out")
	}
	if len(remote.calls) != 0 {
		t.Fatal("remote shred must not run after local failure")
	}
}

func TestRemoteShredderStopsOnRemoteFailure(t *testing.T) {
	local := &fakeShredder{}
	failed := &fakePrivacyClient{err: errors.New("remote unavailable")}
	if err := NewRemoteShredder(local, RemoteTarget{Client: failed, Token: "token"}).Shred(context.Background(), "user-1", "reason"); err == nil {
		t.Fatal("remote failure must be returned")
	}
	if len(local.calls) != 1 || len(failed.calls) != 1 {
		t.Fatal("local and failed remote must each be attempted once")
	}
}
