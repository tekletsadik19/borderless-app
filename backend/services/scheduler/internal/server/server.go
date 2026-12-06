// Package server is the scheduler's gRPC surface. The caller is the
// x-user-id the api-gateway sets after verifying the bearer token.
package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	schedulerv1 "github.com/borderless/backend/gen/go/scheduler/v1"
	"github.com/borderless/backend/services/scheduler/internal/plan"
	"github.com/borderless/backend/services/scheduler/internal/postgres"
)

// Store is what the API needs from persistence.
type Store interface {
	CreatePlan(ctx context.Context, p plan.Plan) (plan.Plan, error)
	ListPlans(ctx context.Context, user string) ([]plan.Plan, error)
	GetPlan(ctx context.Context, user, id string) (plan.Plan, error)
	SetStatus(ctx context.Context, user, id string, to plan.Status, next time.Time) (plan.Plan, error)
	CreateAlert(ctx context.Context, user string, target float64, above bool) (postgres.Alert, error)
	ListAlerts(ctx context.Context, user string) ([]postgres.Alert, error)
	DeleteAlert(ctx context.Context, user, id string) error
}

// MaxPlansPerUser and MaxAlertsPerUser stop a runaway client.
const (
	MaxPlansPerUser  = 20
	MaxAlertsPerUser = 20
	maxPlanAmount    = 1_000_000 // EUR 10,000.00 in cents; the limits engine still decides at run time
)

// Server implements schedulerv1.SchedulerServiceServer.
type Server struct {
	schedulerv1.UnimplementedSchedulerServiceServer
	Store Store
	Now   func() time.Time
}

func user(ctx context.Context) (string, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := md.Get("x-user-id"); len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			return strings.TrimSpace(v[0]), nil
		}
	}
	return "", status.Error(codes.Unauthenticated, "missing x-user-id")
}

var freqToProto = map[plan.Frequency]schedulerv1.Frequency{
	plan.Weekly: schedulerv1.Frequency_FREQUENCY_WEEKLY, plan.Biweekly: schedulerv1.Frequency_FREQUENCY_BIWEEKLY, plan.Monthly: schedulerv1.Frequency_FREQUENCY_MONTHLY,
}
var freqFromProto = map[schedulerv1.Frequency]plan.Frequency{
	schedulerv1.Frequency_FREQUENCY_WEEKLY: plan.Weekly, schedulerv1.Frequency_FREQUENCY_BIWEEKLY: plan.Biweekly, schedulerv1.Frequency_FREQUENCY_MONTHLY: plan.Monthly,
}
var statusToProto = map[plan.Status]schedulerv1.PlanStatus{
	plan.Active: schedulerv1.PlanStatus_PLAN_STATUS_ACTIVE, plan.Paused: schedulerv1.PlanStatus_PLAN_STATUS_PAUSED, plan.Cancelled: schedulerv1.PlanStatus_PLAN_STATUS_CANCELLED,
}

func planToProto(p plan.Plan) *schedulerv1.Plan {
	return &schedulerv1.Plan{
		PlanId: p.ID, RecipientId: p.RecipientID,
		SendAmount: &commonv1.Money{CurrencyCode: p.Currency, MinorUnits: p.AmountMinor},
		Frequency:  freqToProto[p.Frequency], Purpose: p.Purpose, Status: statusToProto[p.Status],
		NextRunUnix: p.NextRunAt.Unix(), PausedReason: p.PausedReason,
	}
}

// validID is false for anything that cannot be a stored id, so a made-up id
// is "not found" rather than a database error.
func validID(id string) bool { _, err := uuid.Parse(id); return err == nil }

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// CreatePlan implements schedulerv1.SchedulerServiceServer.
func (s *Server) CreatePlan(ctx context.Context, req *schedulerv1.CreatePlanRequest) (*schedulerv1.CreatePlanResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	f, ok := freqFromProto[req.GetFrequency()]
	amt := req.GetSendAmount()
	switch {
	case strings.TrimSpace(req.GetRecipientId()) == "":
		return nil, status.Error(codes.InvalidArgument, "recipient_id is required")
	case strings.TrimSpace(req.GetIdempotencyKey()) == "":
		return nil, status.Error(codes.InvalidArgument, "idempotency_key is required")
	case !ok:
		return nil, status.Error(codes.InvalidArgument, "frequency is required")
	case amt.GetCurrencyCode() != "EUR" || amt.GetMinorUnits() <= 0 || amt.GetMinorUnits() > maxPlanAmount:
		return nil, status.Error(codes.InvalidArgument, "send_amount must be a positive EUR amount within limits")
	}
	first := time.Unix(req.GetFirstRunUnix(), 0).UTC()
	if first.Before(s.now().Add(-time.Minute)) || first.After(s.now().AddDate(1, 0, 0)) {
		return nil, status.Error(codes.InvalidArgument, "first_run must be within the next year")
	}
	existing, err := s.Store.ListPlans(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list plans")
	}
	if len(existing) >= MaxPlansPerUser {
		return nil, status.Error(codes.ResourceExhausted, "too many recurring transfers")
	}
	p, err := s.Store.CreatePlan(ctx, plan.Plan{
		UserID: u, RecipientID: strings.TrimSpace(req.GetRecipientId()), AmountMinor: amt.GetMinorUnits(), Currency: "EUR",
		Frequency: f, AnchorDay: first.Day(), Purpose: strings.TrimSpace(req.GetPurpose()), NextRunAt: first, IdempotencyKey: req.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, status.Error(codes.Internal, "could not create plan")
	}
	return &schedulerv1.CreatePlanResponse{Plan: planToProto(p)}, nil
}

// ListPlans implements schedulerv1.SchedulerServiceServer.
func (s *Server) ListPlans(ctx context.Context, _ *schedulerv1.ListPlansRequest) (*schedulerv1.ListPlansResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := s.Store.ListPlans(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list plans")
	}
	out := &schedulerv1.ListPlansResponse{}
	for _, p := range ps {
		out.Plans = append(out.Plans, planToProto(p))
	}
	return out, nil
}

func (s *Server) transition(ctx context.Context, id string, to plan.Status) (*schedulerv1.Plan, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if !validID(id) {
		return nil, status.Error(codes.NotFound, "plan not found")
	}
	var next time.Time
	if to == plan.Active {
		cur, err := s.Store.GetPlan(ctx, u, id)
		if errors.Is(err, postgres.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "plan not found")
		} else if err != nil {
			return nil, status.Error(codes.Internal, "could not read plan")
		}
		if next, err = plan.NextAfter(cur.NextRunAt, s.now(), cur.Frequency, cur.AnchorDay); err != nil {
			return nil, status.Error(codes.Internal, "could not schedule")
		}
	}
	p, err := s.Store.SetStatus(ctx, u, id, to, next)
	if errors.Is(err, postgres.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "plan not found")
	} else if err != nil {
		return nil, status.Error(codes.Internal, "could not update plan")
	}
	return planToProto(p), nil
}

// PausePlan implements schedulerv1.SchedulerServiceServer.
func (s *Server) PausePlan(ctx context.Context, r *schedulerv1.PausePlanRequest) (*schedulerv1.PausePlanResponse, error) {
	p, err := s.transition(ctx, r.GetPlanId(), plan.Paused)
	if err != nil {
		return nil, err
	}
	return &schedulerv1.PausePlanResponse{Plan: p}, nil
}

// ResumePlan implements schedulerv1.SchedulerServiceServer.
func (s *Server) ResumePlan(ctx context.Context, r *schedulerv1.ResumePlanRequest) (*schedulerv1.ResumePlanResponse, error) {
	p, err := s.transition(ctx, r.GetPlanId(), plan.Active)
	if err != nil {
		return nil, err
	}
	return &schedulerv1.ResumePlanResponse{Plan: p}, nil
}

// CancelPlan implements schedulerv1.SchedulerServiceServer.
func (s *Server) CancelPlan(ctx context.Context, r *schedulerv1.CancelPlanRequest) (*schedulerv1.CancelPlanResponse, error) {
	p, err := s.transition(ctx, r.GetPlanId(), plan.Cancelled)
	if err != nil {
		return nil, err
	}
	return &schedulerv1.CancelPlanResponse{Plan: p}, nil
}

func alertToProto(a postgres.Alert) *schedulerv1.RateAlert {
	return &schedulerv1.RateAlert{AlertId: a.ID, TargetRate: a.TargetRate, NotifyWhenAbove: a.NotifyAbove, Fired: a.Fired}
}

// CreateRateAlert implements schedulerv1.SchedulerServiceServer.
func (s *Server) CreateRateAlert(ctx context.Context, req *schedulerv1.CreateRateAlertRequest) (*schedulerv1.CreateRateAlertResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if t := req.GetTargetRate(); !(t > 0 && t < 100000) {
		return nil, status.Error(codes.InvalidArgument, "target_rate must be positive")
	}
	existing, err := s.Store.ListAlerts(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list alerts")
	}
	if len(existing) >= MaxAlertsPerUser {
		return nil, status.Error(codes.ResourceExhausted, "too many rate alerts")
	}
	a, err := s.Store.CreateAlert(ctx, u, req.GetTargetRate(), req.GetNotifyWhenAbove())
	if err != nil {
		return nil, status.Error(codes.Internal, "could not create alert")
	}
	return &schedulerv1.CreateRateAlertResponse{Alert: alertToProto(a)}, nil
}

// ListRateAlerts implements schedulerv1.SchedulerServiceServer.
func (s *Server) ListRateAlerts(ctx context.Context, _ *schedulerv1.ListRateAlertsRequest) (*schedulerv1.ListRateAlertsResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	as, err := s.Store.ListAlerts(ctx, u)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not list alerts")
	}
	out := &schedulerv1.ListRateAlertsResponse{}
	for _, a := range as {
		out.Alerts = append(out.Alerts, alertToProto(a))
	}
	return out, nil
}

// DeleteRateAlert implements schedulerv1.SchedulerServiceServer.
func (s *Server) DeleteRateAlert(ctx context.Context, r *schedulerv1.DeleteRateAlertRequest) (*schedulerv1.DeleteRateAlertResponse, error) {
	u, err := user(ctx)
	if err != nil {
		return nil, err
	}
	if !validID(r.GetAlertId()) {
		return nil, status.Error(codes.NotFound, "alert not found")
	}
	if err := s.Store.DeleteAlert(ctx, u, r.GetAlertId()); errors.Is(err, postgres.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "alert not found")
	} else if err != nil {
		return nil, status.Error(codes.Internal, "could not delete alert")
	}
	return &schedulerv1.DeleteRateAlertResponse{}, nil
}
