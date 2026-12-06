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
	"github.com/borderless/backend/services/partner-adapters/internal/postgres"
	"github.com/borderless/backend/services/partner-adapters/internal/registry"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

// panicky fails the test if the simulator is ever reached.
type panicky struct{ t *testing.T }

func (p panicky) fail() {
	p.t.Helper()
	p.t.Fatal("the simulator was reached while simulation is disallowed")
}

func (p panicky) Deposit(context.Context, adapters.YieldRequest) (adapters.YieldResult, error) {
	p.fail()
	return adapters.YieldResult{}, nil
}

func (p panicky) Redeem(context.Context, adapters.YieldRequest) (adapters.YieldResult, error) {
	p.fail()
	return adapters.YieldResult{}, nil
}

func (p panicky) GetBalance(context.Context, string, string) (adapters.Money, error) {
	p.fail()
	return adapters.Money{}, nil
}

func (p panicky) GetRate(context.Context, string, string) (adapters.YieldRate, error) {
	p.fail()
	return adapters.YieldRate{}, nil
}

func (p panicky) ResolveAccountName(context.Context, adapters.AccountNameRequest) (adapters.AccountNameResult, error) {
	p.fail()
	return adapters.AccountNameResult{}, nil
}

func (p panicky) GetPayoutStatement(context.Context, string, time.Time) (adapters.PayoutStatement, error) {
	p.fail()
	return adapters.PayoutStatement{}, nil
}

type statementsFunc func(context.Context, string, time.Time) (adapters.PayoutStatement, error)

func (f statementsFunc) GetPayoutStatement(ctx context.Context, partnerID string, day time.Time) (adapters.PayoutStatement, error) {
	return f(ctx, partnerID, day)
}

// guardedServer is a Server whose registry disallows simulation.
func guardedServer(t *testing.T, store registry.Store) (*Server, *memKyc) {
	t.Helper()
	records := newMemKyc()
	p := panicky{t}
	s := &Server{
		Registry: registry.NewWithPolicy(store, false), RegistryStore: store,
		Yield: p, Names: p, Statements: statementsFunc(p.GetPayoutStatement), KycRecords: records,
	}
	s.KycSimulated = func(string) adapters.IdentityVerificationPort {
		t.Fatal("the KYC simulator was reached while simulation is disallowed")
		return nil
	}
	return s, records
}

// Every partner RPC refuses, with FAILED_PRECONDITION, to fall through to
// a simulator when simulation is disallowed: by default (no row), with an
// explicit SIMULATED row, and with a LIVE row for a capability that has no
// live adapter yet.
func TestSimulationDisallowed_EveryRPCFailsClosed(t *testing.T) {
	ctx := context.Background()
	eur := &commonv1.Money{CurrencyCode: "EUR", MinorUnits: 100}
	stores := map[string]registry.Store{
		"no row":              emptyStore{},
		"explicit SIMULATED":  modeStore{mode: adapters.ModeSimulated},
		"LIVE without driver": modeStore{mode: adapters.ModeLiveProd},
	}
	for name, store := range stores {
		s, _ := guardedServer(t, store)
		calls := map[string]func() error{
			"InitiatePayIn": func() error {
				_, err := s.InitiatePayIn(ctx, &partneradaptersv1.InitiatePayInRequest{IdempotencyKey: "k", PartnerId: "sepa", Amount: eur})
				return err
			},
			"InitiatePayout": func() error {
				_, err := s.InitiatePayout(ctx, &partneradaptersv1.InitiatePayoutRequest{IdempotencyKey: "k", PartnerId: "telebirr", Amount: eur})
				return err
			},
			"DepositYield": func() error {
				_, err := s.DepositYield(ctx, &partneradaptersv1.DepositYieldRequest{IdempotencyKey: "k", PartnerId: "sim_yield", Amount: eur})
				return err
			},
			"GetYieldBalance": func() error {
				_, err := s.GetYieldBalance(ctx, &partneradaptersv1.GetYieldBalanceRequest{PartnerId: "sim_yield", CurrencyCode: "EUR"})
				return err
			},
			"GetYieldRate": func() error {
				_, err := s.GetYieldRate(ctx, &partneradaptersv1.GetYieldRateRequest{PartnerId: "sim_yield", CurrencyCode: "EUR"})
				return err
			},
			"ResolveAccountName": func() error {
				_, err := s.ResolveAccountName(ctx, &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr", AccountReference: "911223344"})
				return err
			},
			"GetPayoutStatement": func() error {
				_, err := s.GetPayoutStatement(ctx, &partneradaptersv1.GetPayoutStatementRequest{PartnerId: "telebirr", ValueDate: "2026-12-01"})
				return err
			},
		}
		if name != "LIVE without driver" { // KYC has a live driver; covered below
			calls["CreateKycApplicant"] = func() error {
				_, err := s.CreateKycApplicant(ctx, &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"})
				return err
			}
			calls["IssueKycSdkToken"] = func() error {
				_, err := s.IssueKycSdkToken(ctx, &partneradaptersv1.IssueKycSdkTokenRequest{PartnerId: "sumsub", UserId: "u1"})
				return err
			}
		}
		for rpc, call := range calls {
			if err := call(); status.Code(err) != codes.FailedPrecondition {
				t.Errorf("%s, %s: err = %v, want FAILED_PRECONDITION", name, rpc, err)
			}
		}
	}
}

func TestSimulationDisallowed_SimulatedApplicantRefused(t *testing.T) {
	s, records := guardedServer(t, modeStore{mode: adapters.ModeLiveSandbox})
	_, _ = records.InsertApplicant(context.Background(), postgres.KycApplicant{ApplicantID: "sim-approved-1", PartnerID: "sumsub", UserID: "u1", Simulated: true})
	_, err := s.GetKycReview(context.Background(), &partneradaptersv1.GetKycReviewRequest{PartnerId: "sumsub", ApplicantId: "sim-approved-1"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("err = %v, want FAILED_PRECONDITION", err)
	}
}

func TestSimulationDisallowed_LiveKycStillWorks(t *testing.T) {
	live := &fakeLive{mode: adapters.ModeLiveProd}
	s, _ := guardedServer(t, modeStore{mode: adapters.ModeLiveProd})
	s.KycLive = live
	res, err := s.CreateKycApplicant(context.Background(), &partneradaptersv1.CreateKycApplicantRequest{PartnerId: "sumsub", UserId: "u1"})
	if err != nil || res.GetApplicantId() != "live-1" || res.GetSimulated() {
		t.Fatalf("live KYC: %v, %v", res, err)
	}
}

func TestSimulationAllowed_SimulatorStillServes(t *testing.T) {
	r := &simulated.NameResolver{Registry: emptyStore{}, Latency: simulated.LatencyProfile{}, NoBaselineFailures: true}
	s := &Server{Registry: registry.New(emptyStore{}), RegistryStore: emptyStore{}, Names: r}
	got, err := s.ResolveAccountName(context.Background(), &partneradaptersv1.ResolveAccountNameRequest{PartnerId: "telebirr", AccountReference: "911223344"})
	if err != nil || !got.GetSimulated() {
		t.Fatalf("got %v, %v", got, err)
	}
}
