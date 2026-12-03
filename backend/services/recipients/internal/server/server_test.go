package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

type store struct{ rows []recipients.Recipient }

func (s *store) Insert(_ context.Context, r recipients.Recipient) error {
	for _, x := range s.rows {
		if x.UserID == r.UserID && x.AccountRef == r.AccountRef && x.Rail == r.Rail {
			return recipients.ErrDuplicate
		}
	}
	s.rows = append(s.rows, r)
	return nil
}
func (s *store) List(_ context.Context, u string) ([]recipients.Recipient, error) {
	var out []recipients.Recipient
	for _, r := range s.rows {
		if r.UserID == u {
			out = append(out, r)
		}
	}
	return out, nil
}
func (s *store) Get(_ context.Context, u, id string) (recipients.Recipient, error) {
	for _, r := range s.rows {
		if r.UserID == u && r.ID == id {
			return r, nil
		}
	}
	return recipients.Recipient{}, recipients.ErrNotFound
}
func (s *store) Rename(_ context.Context, u, id, n string) (recipients.Recipient, error) {
	for i, r := range s.rows {
		if r.UserID == u && r.ID == id {
			s.rows[i].DisplayName = n
			return s.rows[i], nil
		}
	}
	return recipients.Recipient{}, recipients.ErrNotFound
}
func (s *store) Remove(context.Context, string, string) error { return recipients.ErrNotFound }
func (s *store) CountActive(ctx context.Context, u string) (int, error) {
	l, _ := s.List(ctx, u)
	return len(l), nil
}

type names struct{ down bool }

func (n names) ResolveName(_ context.Context, _ recipients.Rail, ref, _ string) (string, bool, error) {
	if n.down {
		return "", false, recipients.ErrLookupUnavailable
	}
	if ref == "911223344" {
		return "Tigist Alemu", true, nil
	}
	return "", false, nil
}

func newServer(n names) *Server {
	return &Server{Svc: &recipients.Service{
		Store: &store{}, Names: n, NewID: uuid.NewString, Now: time.Now,
	}}
}

func as(user string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", user))
}

func TestServer_AddListRename(t *testing.T) {
	s := newServer(names{})
	ctx := as("u1")

	chk, err := s.CheckRecipientName(ctx, &recipientsv1.CheckRecipientNameRequest{Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "0911223344"})
	if err != nil || !chk.GetFound() || chk.GetResolvedName() != "Tigist Alemu" {
		t.Fatalf("check: %v, %v", chk, err)
	}
	add, err := s.AddRecipient(ctx, &recipientsv1.AddRecipientRequest{
		Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "0911223344",
		DisplayName: "Mom", ConfirmedResolvedName: chk.GetResolvedName(),
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListRecipients(ctx, &recipientsv1.ListRecipientsRequest{})
	if err != nil || len(list.GetRecipients()) != 1 {
		t.Fatalf("list: %v, %v", list, err)
	}
	r := list.GetRecipients()[0]
	if r.GetRecipientId() != add.GetRecipientId() || r.GetRail() != recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR || r.GetAccountReference() != "911223344" {
		t.Fatalf("listed %v", r)
	}
	ren, err := s.RenameRecipient(ctx, &recipientsv1.RenameRecipientRequest{RecipientId: add.GetRecipientId(), DisplayName: "Mother"})
	if err != nil || ren.GetRecipient().GetDisplayName() != "Mother" {
		t.Fatalf("rename: %v, %v", ren, err)
	}
}

func TestServer_ErrorCodes(t *testing.T) {
	cases := []struct {
		name string
		srv  *Server
		ctx  context.Context
		req  *recipientsv1.AddRecipientRequest
		want codes.Code
	}{
		{"no user", newServer(names{}), context.Background(), &recipientsv1.AddRecipientRequest{}, codes.Unauthenticated},
		{"bad number", newServer(names{}), as("u1"), &recipientsv1.AddRecipientRequest{Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "12", DisplayName: "A", ConfirmedResolvedName: "B"}, codes.InvalidArgument},
		{"no rail", newServer(names{}), as("u1"), &recipientsv1.AddRecipientRequest{AccountReference: "911223344", DisplayName: "A", ConfirmedResolvedName: "B"}, codes.InvalidArgument},
		{"mismatch", newServer(names{}), as("u1"), &recipientsv1.AddRecipientRequest{Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "911223344", DisplayName: "A", ConfirmedResolvedName: "Wrong Person"}, codes.FailedPrecondition},
		{"partner down", newServer(names{down: true}), as("u1"), &recipientsv1.AddRecipientRequest{Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "911223344", DisplayName: "A", ConfirmedResolvedName: "Tigist Alemu"}, codes.Unavailable},
	}
	for _, c := range cases {
		_, err := c.srv.AddRecipient(c.ctx, c.req)
		if status.Code(err) != c.want {
			t.Errorf("%s: code = %v (%v), want %v", c.name, status.Code(err), err, c.want)
		}
	}

	s := newServer(names{})
	req := &recipientsv1.AddRecipientRequest{Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "911223344", DisplayName: "A", ConfirmedResolvedName: "Tigist Alemu"}
	if _, err := s.AddRecipient(as("u1"), req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRecipient(as("u1"), req); status.Code(err) != codes.AlreadyExists {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := s.RenameRecipient(as("u2"), &recipientsv1.RenameRecipientRequest{RecipientId: "x", DisplayName: "y"}); status.Code(err) != codes.NotFound {
		t.Errorf("rename other's: %v", err)
	}
}

func TestServer_GetRecipientIsScopedToTheCaller(t *testing.T) {
	s := newServer(names{})
	add, err := s.AddRecipient(as("u1"), &recipientsv1.AddRecipientRequest{
		Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "0911223344", DisplayName: "Mom", ConfirmedResolvedName: "Tigist Alemu",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRecipient(as("u1"), &recipientsv1.GetRecipientRequest{RecipientId: add.GetRecipientId()})
	if err != nil || got.GetRecipient().GetAccountReference() != "911223344" || got.GetRecipient().GetResolvedName() != "Tigist Alemu" {
		t.Fatalf("own recipient: %v, %v", got, err)
	}
	if _, err := s.GetRecipient(as("u2"), &recipientsv1.GetRecipientRequest{RecipientId: add.GetRecipientId()}); status.Code(err) != codes.NotFound {
		t.Fatalf("another sender's recipient: %v", err)
	}
}
