package server

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
)

func asUser(id string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", id))
}

func TestTwoUsersReusingAKeyGetDifferentTransfers(t *testing.T) {
	if workflowIDFor("alice", "k1") == workflowIDFor("bob", "k1") {
		t.Fatal("the same idempotency key from two users must not map to one transfer")
	}
	first, retry := workflowIDFor("alice", "k1"), workflowIDFor("alice", "k1")
	if first != retry {
		t.Fatal("a retry by the same user must map to the same transfer")
	}
}

func TestATransferIDNeverCarriesTheAccountID(t *testing.T) {
	if strings.Contains(workflowIDFor("user-8f3a", "k1"), "user-8f3a") {
		t.Fatal("the transfer ID leaks the user ID")
	}
}

func TestOwnedBy_OnlyTheOwnerMaySee(t *testing.T) {
	id := workflowIDFor("alice", "k1")
	if err := ownedBy("alice", id); err != nil {
		t.Fatalf("owner refused: %v", err)
	}
	err := ownedBy("bob", id)
	if status.Code(err) != codes.NotFound {
		t.Fatalf("another user's lookup = %v, want NotFound (the same as a missing transfer)", err)
	}
	if status.Code(ownedBy("alice", "transfer-anything")) != codes.NotFound {
		t.Fatal("an ID outside the caller's prefix must be NotFound")
	}
}

func TestUserID_FailsClosedWithoutOne(t *testing.T) {
	s := &Server{}
	if _, err := s.userID(context.Background()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no x-user-id = %v, want Unauthenticated", err)
	}
	if id, err := s.userID(asUser("u1")); err != nil || id != "u1" {
		t.Fatalf("userID() = %q, %v", id, err)
	}
	dev := &Server{AllowDemoUser: true}
	if id, _ := dev.userID(context.Background()); id != DemoUserID {
		t.Fatalf("demo mode user = %q", id)
	}
}

func TestCreateTransfer_RejectsBadInputBeforeStartingAnything(t *testing.T) {
	s := &Server{} // no Temporal client: reaching it would panic
	for name, req := range map[string]*transfersv1.CreateTransferRequest{
		"no key":       {QuoteId: "q", RecipientId: "telebirr:+251911000000"},
		"unsafe key":   {IdempotencyKey: "a/b", QuoteId: "q", RecipientId: "r"},
		"long key":     {IdempotencyKey: strings.Repeat("a", 65), QuoteId: "q", RecipientId: "r"},
		"no quote":     {IdempotencyKey: "k", RecipientId: "r"},
		"no recipient": {IdempotencyKey: "k", QuoteId: "q"},
	} {
		_, err := s.CreateTransfer(asUser("u1"), req)
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: CreateTransfer = %v, want InvalidArgument", name, err)
		}
	}
	if _, err := s.CreateTransfer(context.Background(), &transfersv1.CreateTransferRequest{IdempotencyKey: "k", QuoteId: "q", RecipientId: "r"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("unauthenticated CreateTransfer = %v", err)
	}
}

func TestGetTransfer_AnotherUsersTransferIsNotFoundWithoutAskingTemporal(t *testing.T) {
	s := &Server{} // reaching Temporal would panic
	_, err := s.GetTransfer(asUser("bob"), &transfersv1.GetTransferRequest{TransferId: workflowIDFor("alice", "k1")})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("GetTransfer(other's) = %v, want NotFound", err)
	}
}

func TestCancelAndRefund_AnotherUsersTransferIsNotFoundWithoutAskingTemporal(t *testing.T) {
	s := &Server{} // reaching Temporal would panic
	id := workflowIDFor("alice", "k1")
	if _, err := s.CancelTransfer(asUser("bob"), &transfersv1.CancelTransferRequest{TransferId: id}); status.Code(err) != codes.NotFound {
		t.Fatalf("CancelTransfer(other's) = %v, want NotFound", err)
	}
	if _, err := s.RequestRefund(asUser("bob"), &transfersv1.RequestRefundRequest{TransferId: id}); status.Code(err) != codes.NotFound {
		t.Fatalf("RequestRefund(other's) = %v, want NotFound", err)
	}
	if _, err := s.CancelTransfer(context.Background(), &transfersv1.CancelTransferRequest{TransferId: id}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated CancelTransfer = %v", err)
	}
}

func TestSagaStatusesMapToTheTerminalProtoOnes(t *testing.T) {
	if toProtoStatus("STATUS_CANCELLED") != transfersv1.Status_STATUS_CANCELLED || toProtoStatus("STATUS_REFUNDED") != transfersv1.Status_STATUS_REFUNDED {
		t.Fatal("cancelled and refunded must reach the app as themselves, not as unspecified")
	}
	if !isTerminal(transfersv1.Status_STATUS_CANCELLED) || !isTerminal(transfersv1.Status_STATUS_REFUNDED) {
		t.Fatal("cancelled and refunded are terminal")
	}
}
