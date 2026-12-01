package clients

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	"github.com/borderless/backend/services/transfers/internal/server"
)

type fakeRecipients struct {
	recipientsv1.RecipientsServiceClient
	resp   *recipientsv1.Recipient
	err    error
	gotUID string
}

func (f *fakeRecipients) GetRecipient(ctx context.Context, _ *recipientsv1.GetRecipientRequest, _ ...grpc.CallOption) (*recipientsv1.GetRecipientResponse, error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	if v := md.Get("x-user-id"); len(v) > 0 {
		f.gotUID = v[0]
	}
	if f.err != nil {
		return nil, f.err
	}
	return &recipientsv1.GetRecipientResponse{Recipient: f.resp}, nil
}

func TestRecipients_ResolvesAsTheSender(t *testing.T) {
	f := &fakeRecipients{resp: &recipientsv1.Recipient{RecipientId: "r1", Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, AccountReference: "911223344", ResolvedName: "Tigist Alemu"}}
	got, err := Recipients{Client: f}.Resolve(context.Background(), "alice", "r1")
	if err != nil {
		t.Fatal(err)
	}
	if f.gotUID != "alice" {
		t.Fatalf("called as %q, want the sender", f.gotUID)
	}
	if got != (server.ResolvedRecipient{ID: "r1", PartnerID: "telebirr", AccountRef: "911223344", Name: "Tigist Alemu"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestRecipients_BankAccountsCarryTheBankCode(t *testing.T) {
	f := &fakeRecipients{resp: &recipientsv1.Recipient{RecipientId: "r2", Rail: recipientsv1.PayoutRail_PAYOUT_RAIL_BANK, AccountReference: "1000123456789", BankCode: "CBE"}}
	got, err := Recipients{Client: f}.Resolve(context.Background(), "alice", "r2")
	if err != nil || got.PartnerID != "bank" || got.AccountRef != "CBE/1000123456789" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestRecipients_ErrorsMap(t *testing.T) {
	for code, want := range map[codes.Code]error{
		codes.NotFound:    server.ErrRecipientNotFound,
		codes.Unavailable: server.ErrRecipientsUnavailable,
	} {
		_, err := Recipients{Client: &fakeRecipients{err: status.Error(code, "x")}}.Resolve(context.Background(), "alice", "r1")
		if !errors.Is(err, want) {
			t.Errorf("%v: err = %v, want %v", code, err, want)
		}
	}
	f := &fakeRecipients{resp: &recipientsv1.Recipient{RecipientId: "r3"}} // unspecified rail
	if _, err := (Recipients{Client: f}).Resolve(context.Background(), "alice", "r3"); err == nil {
		t.Fatal("unknown rail accepted")
	}
}
