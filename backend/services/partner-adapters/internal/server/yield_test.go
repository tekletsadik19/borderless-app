package server

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	partneradaptersv1 "github.com/borderless/backend/gen/go/partneradapters/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

type emptyStore struct{}

func (emptyStore) GetMode(context.Context, string, string) (adapters.Mode, bool, error) {
	return "", false, nil
}

func (emptyStore) ActiveScenario(context.Context, string, string, string) (string, bool, error) {
	return "", false, nil
}

func newYieldServer() *Server {
	y := simulated.NewYieldAdapter(emptyStore{})
	y.Latency = simulated.LatencyProfile{Min: time.Millisecond, Max: 2 * time.Millisecond}
	y.FailureRate = 0
	return &Server{Registry: registry.New(emptyStore{}), RegistryStore: emptyStore{}, Yield: y}
}

func eurMoney(minor int64) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: "EUR", MinorUnits: minor}
}

func TestDepositRedeemYield_RoundTrip(t *testing.T) {
	s := newYieldServer()
	ctx := context.Background()

	dep, err := s.DepositYield(ctx, &partneradaptersv1.DepositYieldRequest{IdempotencyKey: "a", PartnerId: "sim_yield", Amount: eurMoney(10000)})
	if err != nil || dep.GetStatus() != partneradaptersv1.YieldStatus_YIELD_STATUS_SETTLED {
		t.Fatalf("DepositYield() = %v, %v; want settled", dep, err)
	}
	bal, _ := s.GetYieldBalance(ctx, &partneradaptersv1.GetYieldBalanceRequest{PartnerId: "sim_yield", CurrencyCode: "EUR"})
	if bal.GetBalance().GetMinorUnits() != 10000 {
		t.Fatalf("balance = %d, want 10000", bal.GetBalance().GetMinorUnits())
	}

	red, err := s.RedeemYield(ctx, &partneradaptersv1.RedeemYieldRequest{IdempotencyKey: "b", PartnerId: "sim_yield", Amount: eurMoney(10000)})
	if err != nil || red.GetStatus() != partneradaptersv1.YieldStatus_YIELD_STATUS_SETTLED {
		t.Fatalf("RedeemYield() = %v, %v; want settled", red, err)
	}
}

func TestRedeemYield_OverBalance_ReportsDeclined(t *testing.T) {
	s := newYieldServer()
	res, err := s.RedeemYield(context.Background(), &partneradaptersv1.RedeemYieldRequest{IdempotencyKey: "c", PartnerId: "sim_yield", Amount: eurMoney(500)})
	if err != nil {
		t.Fatalf("RedeemYield() error = %v, want a FAILED response, not an RPC error", err)
	}
	if res.GetStatus() != partneradaptersv1.YieldStatus_YIELD_STATUS_FAILED || res.GetFailureReason() != "DECLINED" {
		t.Fatalf("RedeemYield() = %v, want FAILED/DECLINED", res)
	}
}

func TestDepositYield_Validation(t *testing.T) {
	s := newYieldServer()
	for name, req := range map[string]*partneradaptersv1.DepositYieldRequest{
		"missing key":     {PartnerId: "sim_yield", Amount: eurMoney(100)},
		"missing partner": {IdempotencyKey: "k", Amount: eurMoney(100)},
		"zero amount":     {IdempotencyKey: "k", PartnerId: "sim_yield", Amount: eurMoney(0)},
	} {
		_, err := s.DepositYield(context.Background(), req)
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: code = %v, want InvalidArgument", name, status.Code(err))
		}
	}
}

func TestGetYieldRate_ReturnsVariableQuote(t *testing.T) {
	s := newYieldServer()
	rate, err := s.GetYieldRate(context.Background(), &partneradaptersv1.GetYieldRateRequest{PartnerId: "sim_yield", CurrencyCode: "EUR"})
	if err != nil || rate.GetAnnualBasisPoints() != simulated.DefaultYieldRateBps || rate.GetAsOfUnix() == 0 {
		t.Fatalf("GetYieldRate() = %v, %v", rate, err)
	}
}
