package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	screeningv1 "github.com/borderless/backend/gen/go/screening/v1"
	"github.com/borderless/backend/services/compliance/internal/screening"
)

// Screening implements screeningv1.ScreeningServiceServer over
// internal/screening.Service.
type Screening struct {
	screeningv1.UnimplementedScreeningServiceServer

	Svc    *screening.Service
	Logger *slog.Logger
}

var _ screeningv1.ScreeningServiceServer = (*Screening)(nil)

// ScreenCustomer implements screeningv1.ScreeningServiceServer.
func (s *Screening) ScreenCustomer(ctx context.Context, req *screeningv1.ScreenCustomerRequest) (*screeningv1.ScreenCustomerResponse, error) {
	sc, err := s.Svc.ScreenCustomer(ctx, screening.Subject{
		ID: req.GetUserId(), FullName: req.GetFullName(), BirthDate: req.GetBirthDate(), Nationality: req.GetNationality(),
	})
	if err != nil {
		return nil, s.screenError(err)
	}
	return &screeningv1.ScreenCustomerResponse{Decision: decision(sc)}, nil
}

// ScreenBeneficiary implements screeningv1.ScreeningServiceServer.
func (s *Screening) ScreenBeneficiary(ctx context.Context, req *screeningv1.ScreenBeneficiaryRequest) (*screeningv1.ScreenBeneficiaryResponse, error) {
	sc, err := s.Svc.ScreenBeneficiary(ctx, screening.Subject{
		ID: req.GetRecipientId(), OwnerUserID: req.GetOwnerUserId(), FullName: req.GetFullName(),
	})
	if err != nil {
		return nil, s.screenError(err)
	}
	return &screeningv1.ScreenBeneficiaryResponse{Decision: decision(sc)}, nil
}

func (s *Screening) screenError(err error) error {
	switch {
	case errors.Is(err, screening.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, screening.ErrUnavailable):
		s.Logger.Error("sanctions screening unavailable", "error", err)
		return status.Error(codes.Unavailable, "sanctions screening is unavailable; the party is not cleared")
	default:
		s.Logger.Error("sanctions screening failed", "error", err)
		return status.Error(codes.Internal, "screening failed")
	}
}

func decision(sc screening.Screening) *screeningv1.Decision {
	d := &screeningv1.Decision{ScreeningId: sc.ID, Outcome: toProtoScreeningOutcome(sc.Effective())}
	if sc.Effective().Blocking() {
		d.CaseId = sc.CaseID
	}
	return d
}

// ListScreeningCases implements screeningv1.ScreeningServiceServer.
func (s *Screening) ListScreeningCases(ctx context.Context, req *screeningv1.ListScreeningCasesRequest) (*screeningv1.ListScreeningCasesResponse, error) {
	limit := int(req.GetPage().GetPageSize())
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cases, err := s.Svc.ListCases(ctx, fromProtoCaseStatus(req.GetStatus()), req.GetPage().GetPageToken(), limit)
	if errors.Is(err, screening.ErrInvalid) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list cases: %v", err)
	}
	resp := &screeningv1.ListScreeningCasesResponse{Page: &commonv1.PageResponse{}}
	for _, c := range cases {
		resp.Cases = append(resp.Cases, toProtoCase(c))
	}
	if len(cases) == limit {
		resp.Page.NextPageToken = cases[len(cases)-1].ID
	}
	return resp, nil
}

// ResolveScreeningCase implements screeningv1.ScreeningServiceServer.
func (s *Screening) ResolveScreeningCase(ctx context.Context, req *screeningv1.ResolveScreeningCaseRequest) (*screeningv1.ResolveScreeningCaseResponse, error) {
	var st screening.CaseStatus
	switch req.GetDecision() {
	case screeningv1.CaseDecision_CASE_DECISION_FALSE_POSITIVE:
		st = screening.CaseFalsePositive
	case screeningv1.CaseDecision_CASE_DECISION_TRUE_MATCH:
		st = screening.CaseTrueMatch
	default:
		return nil, status.Error(codes.InvalidArgument, "decision is required")
	}
	c, err := s.Svc.ResolveCase(ctx, req.GetCaseId(), st, req.GetDecidedBy(), req.GetNote())
	switch {
	case errors.Is(err, screening.ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, screening.ErrCaseNotFound):
		return nil, status.Errorf(codes.NotFound, "case %s not found", req.GetCaseId())
	case errors.Is(err, screening.ErrCaseDecided):
		return nil, status.Errorf(codes.FailedPrecondition, "case %s is already decided", req.GetCaseId())
	case errors.Is(err, screening.ErrAuditUnavailable):
		return nil, status.Errorf(codes.Unavailable, "nothing was decided: %v", err)
	case err != nil:
		return nil, status.Errorf(codes.Internal, "resolve case: %v", err)
	}
	return &screeningv1.ResolveScreeningCaseResponse{Case: toProtoCase(c)}, nil
}

// GetListStatus implements screeningv1.ScreeningServiceServer.
func (s *Screening) GetListStatus(ctx context.Context, _ *screeningv1.GetListStatusRequest) (*screeningv1.GetListStatusResponse, error) {
	states, err := s.Svc.ListStates(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list status: %v", err)
	}
	resp := &screeningv1.GetListStatusResponse{MaxAge: s.Svc.MaxAge().String()}
	for _, st := range states {
		ls := &screeningv1.ListStatus{Dataset: st.Dataset, Version: st.Version, Stale: st.Stale, Provider: st.Provider}
		if st.Known {
			ls.UpdatedAt = st.UpdatedAt.UTC().Format(time.RFC3339)
		}
		resp.Lists = append(resp.Lists, ls)
	}
	return resp, nil
}

func toProtoScreeningOutcome(o screening.Outcome) screeningv1.ScreeningOutcome {
	switch o {
	case screening.OutcomeClear:
		return screeningv1.ScreeningOutcome_SCREENING_OUTCOME_CLEAR
	case screening.OutcomePotentialMatch:
		return screeningv1.ScreeningOutcome_SCREENING_OUTCOME_POTENTIAL_MATCH
	case screening.OutcomeHit:
		return screeningv1.ScreeningOutcome_SCREENING_OUTCOME_HIT
	default:
		return screeningv1.ScreeningOutcome_SCREENING_OUTCOME_UNSPECIFIED
	}
}

func fromProtoCaseStatus(s screeningv1.CaseStatus) screening.CaseStatus {
	switch s {
	case screeningv1.CaseStatus_CASE_STATUS_FALSE_POSITIVE:
		return screening.CaseFalsePositive
	case screeningv1.CaseStatus_CASE_STATUS_TRUE_MATCH:
		return screening.CaseTrueMatch
	default:
		return screening.CaseOpen
	}
}

func toProtoCaseStatus(s screening.CaseStatus) screeningv1.CaseStatus {
	switch s {
	case screening.CaseOpen:
		return screeningv1.CaseStatus_CASE_STATUS_OPEN
	case screening.CaseFalsePositive:
		return screeningv1.CaseStatus_CASE_STATUS_FALSE_POSITIVE
	case screening.CaseTrueMatch:
		return screeningv1.CaseStatus_CASE_STATUS_TRUE_MATCH
	default:
		return screeningv1.CaseStatus_CASE_STATUS_UNSPECIFIED
	}
}

func toProtoCase(c screening.Case) *screeningv1.ScreeningCase {
	kind := screeningv1.SubjectKind_SUBJECT_KIND_BENEFICIARY
	if c.Kind == screening.KindCustomer {
		kind = screeningv1.SubjectKind_SUBJECT_KIND_CUSTOMER
	}
	out := &screeningv1.ScreeningCase{
		CaseId: c.ID, SubjectKind: kind, SubjectId: c.SubjectID, OwnerUserId: c.OwnerUserID,
		Severity: toProtoScreeningOutcome(c.Severity), Status: toProtoCaseStatus(c.Status),
		OpenedAt: c.OpenedAt.UTC().Format(time.RFC3339), ScreeningId: c.ScreeningID, ListVersion: c.ListVersion,
		DecidedBy: c.DecidedBy, Note: c.Note,
	}
	if c.DecidedAt != nil {
		out.DecidedAt = c.DecidedAt.UTC().Format(time.RFC3339)
	}
	for _, m := range c.Matches {
		out.Matches = append(out.Matches, &screeningv1.Match{
			EntityId: m.EntityID, Caption: m.Caption, Score: m.Score, Datasets: m.Datasets, Topics: m.Topics,
		})
	}
	return out
}
