package server

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	billpayv1 "github.com/borderless/backend/gen/go/billpay/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/billpay/internal/biller"
	"github.com/borderless/backend/services/billpay/internal/billpay"
)

type rate float64

func (r rate) Rate(context.Context) (float64, error) { return float64(r), nil }

func srv() *Server {
	return &Server{Svc: &billpay.Service{Rates: rate(150), Biller: &biller.Simulated{}}}
}

func asUser() context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "u"))
}

func TestRequiresUser(t *testing.T) {
	if _, err := srv().ListBillers(context.Background(), &billpayv1.ListBillersRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("%v", err)
	}
}

func TestListBillersAndConfirmName(t *testing.T) {
	s := srv()
	l, err := s.ListBillers(asUser(), &billpayv1.ListBillersRequest{})
	if err != nil || len(l.GetBillers()) != 8 {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := s.ConfirmName(asUser(), &billpayv1.ConfirmNameRequest{BillerId: "eeu", Reference: "12"}); status.Code(err) != codes.NotFound {
		t.Fatalf("short reference: %v", err)
	}
	if r, err := s.ConfirmName(asUser(), &billpayv1.ConfirmNameRequest{BillerId: "eeu", Reference: "123456"}); err != nil || r.GetConfirmedName() == "" {
		t.Fatalf("%v %v", r, err)
	}
}

func TestQuoteBill(t *testing.T) {
	s := srv()
	q, err := s.QuoteBill(asUser(), &billpayv1.QuoteBillRequest{BillerId: "eeu", Amount: &commonv1.Money{CurrencyCode: "ETB", MinorUnits: 1500_00}})
	if err != nil || q.GetPay().GetMinorUnits() != 1010 || q.GetPay().GetCurrencyCode() != "EUR" {
		t.Fatalf("%v %v", q, err)
	}
	if _, err := s.QuoteBill(asUser(), &billpayv1.QuoteBillRequest{Amount: &commonv1.Money{CurrencyCode: "EUR", MinorUnits: 100}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("wrong currency: %v", err)
	}
	if _, err := s.QuoteBill(asUser(), &billpayv1.QuoteBillRequest{Amount: &commonv1.Money{CurrencyCode: "ETB", MinorUnits: 1}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("too small: %v", err)
	}
}

func TestGetReceipt_MadeUpIDIsNotFound(t *testing.T) {
	if _, err := srv().GetReceipt(asUser(), &billpayv1.GetReceiptRequest{ReceiptId: "x"}); status.Code(err) != codes.NotFound {
		t.Fatalf("%v", err)
	}
}
