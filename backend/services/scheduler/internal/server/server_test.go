package server

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	schedulerv1 "github.com/borderless/backend/gen/go/scheduler/v1"
	"github.com/borderless/backend/services/scheduler/internal/plan"
	"github.com/borderless/backend/services/scheduler/internal/postgres"
)

type memStore struct {
	Store
	plans  []plan.Plan
	alerts []postgres.Alert
}

func (m *memStore) ListPlans(context.Context, string) ([]plan.Plan, error) { return m.plans, nil }
func (m *memStore) CreatePlan(_ context.Context, p plan.Plan) (plan.Plan, error) {
	p.ID, p.Status = "11111111-1111-1111-1111-111111111111", plan.Active
	m.plans = append(m.plans, p)
	return p, nil
}
func (m *memStore) ListAlerts(context.Context, string) ([]postgres.Alert, error) {
	return m.alerts, nil
}
func (m *memStore) CreateAlert(_ context.Context, u string, t float64, a bool) (postgres.Alert, error) {
	return postgres.Alert{Alert: plan.Alert{ID: "a1", UserID: u, TargetRate: t, NotifyAbove: a}}, nil
}

var now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func asUser() context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "u"))
}

func code(err error) codes.Code { return status.Code(err) }

func good() *schedulerv1.CreatePlanRequest {
	return &schedulerv1.CreatePlanRequest{
		RecipientId: "rec", SendAmount: &commonv1.Money{CurrencyCode: "EUR", MinorUnits: 5000},
		Frequency: schedulerv1.Frequency_FREQUENCY_MONTHLY, FirstRunUnix: now.Add(48 * time.Hour).Unix(), IdempotencyKey: "k",
	}
}

func TestCreatePlan_Validation(t *testing.T) {
	s := &Server{Store: &memStore{}, Now: func() time.Time { return now }}
	if _, err := s.CreatePlan(context.Background(), good()); code(err) != codes.Unauthenticated {
		t.Fatalf("no user: %v", err)
	}
	mut := map[string]func(*schedulerv1.CreatePlanRequest){
		"no recipient":  func(r *schedulerv1.CreatePlanRequest) { r.RecipientId = "" },
		"no key":        func(r *schedulerv1.CreatePlanRequest) { r.IdempotencyKey = "" },
		"no frequency":  func(r *schedulerv1.CreatePlanRequest) { r.Frequency = 0 },
		"zero amount":   func(r *schedulerv1.CreatePlanRequest) { r.SendAmount.MinorUnits = 0 },
		"not euro":      func(r *schedulerv1.CreatePlanRequest) { r.SendAmount.CurrencyCode = "USD" },
		"too large":     func(r *schedulerv1.CreatePlanRequest) { r.SendAmount.MinorUnits = 99_999_999 },
		"in the past":   func(r *schedulerv1.CreatePlanRequest) { r.FirstRunUnix = now.Add(-time.Hour).Unix() },
		"too far ahead": func(r *schedulerv1.CreatePlanRequest) { r.FirstRunUnix = now.AddDate(2, 0, 0).Unix() },
	}
	for name, m := range mut {
		r := good()
		m(r)
		if _, err := s.CreatePlan(asUser(), r); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	out, err := s.CreatePlan(asUser(), good())
	if err != nil || out.GetPlan().GetStatus() != schedulerv1.PlanStatus_PLAN_STATUS_ACTIVE {
		t.Fatalf("%v %v", out, err)
	}
}

func TestCreatePlan_CapPerUser(t *testing.T) {
	m := &memStore{plans: make([]plan.Plan, MaxPlansPerUser)}
	s := &Server{Store: m, Now: func() time.Time { return now }}
	if _, err := s.CreatePlan(asUser(), good()); code(err) != codes.ResourceExhausted {
		t.Fatalf("%v", err)
	}
}

func TestPlanActions_MadeUpIDIsNotFound(t *testing.T) {
	s := &Server{Store: &memStore{}, Now: func() time.Time { return now }}
	if _, err := s.PausePlan(asUser(), &schedulerv1.PausePlanRequest{PlanId: "not-a-uuid"}); code(err) != codes.NotFound {
		t.Fatalf("%v", err)
	}
	if _, err := s.DeleteRateAlert(asUser(), &schedulerv1.DeleteRateAlertRequest{AlertId: "x"}); code(err) != codes.NotFound {
		t.Fatalf("%v", err)
	}
}

func TestCreateRateAlert_Validation(t *testing.T) {
	s := &Server{Store: &memStore{}}
	for _, v := range []float64{0, -1, 1e9} {
		if _, err := s.CreateRateAlert(asUser(), &schedulerv1.CreateRateAlertRequest{TargetRate: v}); code(err) != codes.InvalidArgument {
			t.Errorf("%v: %v", v, err)
		}
	}
	if out, err := s.CreateRateAlert(asUser(), &schedulerv1.CreateRateAlertRequest{TargetRate: 160, NotifyWhenAbove: true}); err != nil || out.GetAlert().GetTargetRate() != 160 {
		t.Fatalf("%v %v", out, err)
	}
}
