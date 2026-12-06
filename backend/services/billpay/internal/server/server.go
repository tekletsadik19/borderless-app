// Package server is billpay's gRPC surface. The caller is the x-user-id the
// api-gateway sets after verifying the bearer token.
package server

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	billpayv1 "github.com/borderless/backend/gen/go/billpay/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/billpay/internal/biller"
	"github.com/borderless/backend/services/billpay/internal/billpay"
)

// Server implements billpayv1.BillPayServiceServer.
type Server struct {
	billpayv1.UnimplementedBillPayServiceServer
	Svc   *billpay.Service
	Store billpay.Store
}

func user(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			return strings.TrimSpace(v[0]), nil
		}
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

var categories = map[biller.Category]billpayv1.Category{
	biller.School: billpayv1.Category_CATEGORY_SCHOOL, biller.Medical: billpayv1.Category_CATEGORY_MEDICAL,
	biller.Utilities: billpayv1.Category_CATEGORY_UTILITIES, biller.Airtime: billpayv1.Category_CATEGORY_AIRTIME,
	biller.Voucher: billpayv1.Category_CATEGORY_VOUCHER,
}

func money(cur string, minor int64) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: cur, MinorUnits: minor}
}

// ListBillers implements billpayv1.BillPayServiceServer.
func (s *Server) ListBillers(ctx context.Context, _ *billpayv1.ListBillersRequest) (*billpayv1.ListBillersResponse, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	bs, err := s.Svc.Billers(ctx)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "billers unavailable")
	}
	out := &billpayv1.ListBillersResponse{}
	for _, b := range bs {
		out.Billers = append(out.Billers, &billpayv1.Biller{BillerId: b.ID, Name: b.Name, Category: categories[b.Category], ReferenceLabel: b.ReferenceLabel})
	}
	return out, nil
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, billpay.ErrUnknown), errors.Is(err, billpay.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, billpay.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, billpay.ErrPriceMoved):
		return status.Error(codes.FailedPrecondition, billpay.PriceChanged)
	case errors.Is(err, billpay.ErrKeyReused):
		return status.Error(codes.AlreadyExists, "idempotency key was used for a different payment")
	}
	return status.Error(codes.Internal, "bill payment failed")
}

// ConfirmName implements billpayv1.BillPayServiceServer.
func (s *Server) ConfirmName(ctx context.Context, r *billpayv1.ConfirmNameRequest) (*billpayv1.ConfirmNameResponse, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	name, err := s.Svc.ConfirmName(ctx, r.GetBillerId(), r.GetReference())
	if err != nil {
		return nil, mapErr(err)
	}
	return &billpayv1.ConfirmNameResponse{ConfirmedName: name}, nil
}

// QuoteBill implements billpayv1.BillPayServiceServer.
func (s *Server) QuoteBill(ctx context.Context, r *billpayv1.QuoteBillRequest) (*billpayv1.QuoteBillResponse, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	if r.GetAmount().GetCurrencyCode() != "ETB" {
		return nil, status.Error(codes.InvalidArgument, "amount must be in ETB")
	}
	q, err := s.Svc.Price(ctx, r.GetAmount().GetMinorUnits())
	if err != nil {
		return nil, mapErr(err)
	}
	return &billpayv1.QuoteBillResponse{Amount: money("ETB", q.AmountETB), Fee: money("EUR", q.FeeEUR), Pay: money("EUR", q.PayEUR), Rate: q.Rate}, nil
}

func (s *Server) receipt(ctx context.Context, p billpay.Payment) *billpayv1.Receipt {
	r := &billpayv1.Receipt{
		ReceiptId: p.ID, Reference: p.Reference, ConfirmedName: p.ConfirmedName, FailureReason: p.FailureReason,
		Amount: money("ETB", p.AmountETB), Paid: money("EUR", p.PayEUR), CreatedAtUnix: p.CreatedAt.Unix(), VoucherCode: p.VoucherCode,
	}
	switch p.Stage {
	case billpay.Paid:
		r.Status = billpayv1.PaymentStatus_PAYMENT_STATUS_PAID
	case billpay.Failed:
		r.Status = billpayv1.PaymentStatus_PAYMENT_STATUS_FAILED
	default:
		r.Status = billpayv1.PaymentStatus_PAYMENT_STATUS_PENDING
	}
	if bs, err := s.Svc.Billers(ctx); err == nil {
		for _, b := range bs {
			if b.ID == p.BillerID {
				r.BillerName, r.Category = b.Name, categories[b.Category]
			}
		}
	}
	// A voucher code is only shown once the payment is final.
	if p.Stage != billpay.Paid {
		r.VoucherCode = ""
	}
	return r
}

// PayBill implements billpayv1.BillPayServiceServer.
func (s *Server) PayBill(ctx context.Context, r *billpayv1.PayBillRequest) (*billpayv1.PayBillResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if r.GetAmount().GetCurrencyCode() != "ETB" || r.GetMaxPay().GetCurrencyCode() != "EUR" {
		return nil, status.Error(codes.InvalidArgument, "amount must be ETB and max_pay EUR")
	}
	p, err := s.Svc.Pay(ctx, billpay.Request{
		User: u, Key: r.GetIdempotencyKey(), BillerID: r.GetBillerId(), Reference: r.GetReference(), ConfirmedName: r.GetConfirmedName(),
		AmountETB: r.GetAmount().GetMinorUnits(), MaxPayEUR: r.GetMaxPay().GetMinorUnits(),
	})
	if err != nil {
		return nil, mapErr(err)
	}
	return &billpayv1.PayBillResponse{Receipt: s.receipt(ctx, p)}, nil
}

// GetReceipt implements billpayv1.BillPayServiceServer.
func (s *Server) GetReceipt(ctx context.Context, r *billpayv1.GetReceiptRequest) (*billpayv1.GetReceiptResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if _, perr := uuid.Parse(r.GetReceiptId()); perr != nil {
		return nil, status.Error(codes.NotFound, "receipt not found")
	}
	p, err := s.Store.Get(ctx, u, r.GetReceiptId())
	if err != nil {
		return nil, mapErr(err)
	}
	return &billpayv1.GetReceiptResponse{Receipt: s.receipt(ctx, p)}, nil
}

// ListReceipts implements billpayv1.BillPayServiceServer.
func (s *Server) ListReceipts(ctx context.Context, r *billpayv1.ListReceiptsRequest) (*billpayv1.ListReceiptsResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	limit := int(r.GetLimit())
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	ps, err := s.Store.List(ctx, u, limit)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list receipts")
	}
	out := &billpayv1.ListReceiptsResponse{}
	for _, p := range ps {
		out.Receipts = append(out.Receipts, s.receipt(ctx, p))
	}
	return out, nil
}
