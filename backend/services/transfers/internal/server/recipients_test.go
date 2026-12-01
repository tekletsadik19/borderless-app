package server

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/borderless/backend/services/transfers/internal/saga"
)

type fakeResolver struct {
	byUser map[string]map[string]ResolvedRecipient
	err    error
}

func (f fakeResolver) Resolve(_ context.Context, userID, id string) (ResolvedRecipient, error) {
	if f.err != nil {
		return ResolvedRecipient{}, f.err
	}
	r, ok := f.byUser[userID][id]
	if !ok {
		return ResolvedRecipient{}, ErrRecipientNotFound
	}
	return r, nil
}

var mom = ResolvedRecipient{ID: "r1", PartnerID: "telebirr", AccountRef: "911223344", Name: "Tigist Alemu"}

func TestResolveRecipient_PaysTheSendersSavedRecipient(t *testing.T) {
	s := &Server{Recipients: fakeResolver{byUser: map[string]map[string]ResolvedRecipient{"alice": {"r1": mom}}}}
	var in saga.Input
	if err := s.resolveRecipient(context.Background(), "alice", "r1", &in); err != nil {
		t.Fatal(err)
	}
	if in.RecipientID != "telebirr:911223344" || in.SavedRecipientID != "r1" || in.RecipientName != "Tigist Alemu" {
		t.Fatalf("input = %+v", in)
	}
}

func TestResolveRecipient_RefusesWhatTheSenderDidNotSave(t *testing.T) {
	s := &Server{Recipients: fakeResolver{byUser: map[string]map[string]ResolvedRecipient{"alice": {"r1": mom}}}}
	for _, c := range []struct{ user, id string }{
		{"bob", "r1"},                   // someone else's recipient
		{"alice", "telebirr:911223344"}, // a raw account, never accepted with a recipients service
		{"alice", "gone"},
	} {
		var in saga.Input
		err := s.resolveRecipient(context.Background(), c.user, c.id, &in)
		if status.Code(err) != codes.FailedPrecondition || in.RecipientID != "" {
			t.Errorf("%s pays %q: err = %v, input = %+v", c.user, c.id, err, in)
		}
	}
}

func TestResolveRecipient_FailsClosed(t *testing.T) {
	var in saga.Input
	if err := (&Server{}).resolveRecipient(context.Background(), "alice", "telebirr:911223344", &in); status.Code(err) != codes.Unavailable {
		t.Fatalf("no recipients service, raw not allowed: %v", err)
	}
	if err := (&Server{Recipients: fakeResolver{err: ErrRecipientsUnavailable}}).resolveRecipient(context.Background(), "alice", "r1", &in); status.Code(err) != codes.Unavailable {
		t.Fatalf("recipients down: %v", err)
	}
	if err := (&Server{Recipients: fakeResolver{err: errors.New("boom")}}).resolveRecipient(context.Background(), "alice", "r1", &in); status.Code(err) != codes.Internal {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolveRecipient_RawOnlyWhenExplicitlyAllowed(t *testing.T) {
	s := &Server{AllowRawRecipients: true}
	var in saga.Input
	if err := s.resolveRecipient(context.Background(), "alice", "telebirr:911223344", &in); err != nil || in.RecipientID != "telebirr:911223344" {
		t.Fatalf("raw allowed: %v, %+v", err, in)
	}
	if err := s.resolveRecipient(context.Background(), "alice", "no-colon", &in); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("malformed raw: %v", err)
	}
}

func TestRecipientIDOf_PrefersTheSavedRecipient(t *testing.T) {
	if got := recipientIDOf(saga.State{RecipientID: "telebirr:911223344", SavedRecipientID: "r1"}); got != "r1" {
		t.Fatalf("got %q", got)
	}
	if got := recipientIDOf(saga.State{RecipientID: "telebirr:911223344"}); got != "telebirr:911223344" {
		t.Fatalf("legacy transfer: got %q", got)
	}
}
