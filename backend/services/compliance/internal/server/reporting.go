package server

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
	"github.com/borderless/backend/services/compliance/internal/monitoring"
)

// FileSuspiciousActivityReport implements the internal STR filing workflow.
func (s *Server) FileSuspiciousActivityReport(ctx context.Context, req *compliancev1.FileSuspiciousActivityReportRequest) (*compliancev1.FileSuspiciousActivityReportResponse, error) {
	if s.Monitoring == nil {
		return nil, status.Error(codes.Unimplemented, "STR reporting is not configured")
	}
	if req.GetCaseId() == "" || req.GetIdempotencyKey() == "" || req.GetFiledBy() == "" || req.GetNarrative() == "" {
		return nil, status.Error(codes.InvalidArgument, "case_id, idempotency_key, filed_by and narrative are required")
	}
	r, err := s.Monitoring.FileReport(ctx, req.GetCaseId(), req.GetIdempotencyKey(), req.GetFiledBy(), req.GetNarrative())
	if errors.Is(err, monitoring.ErrCaseNotFound) {
		return nil, status.Error(codes.NotFound, "monitoring case not found")
	}
	if errors.Is(err, monitoring.ErrCaseClosed) || errors.Is(err, monitoring.ErrReportExists) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if errors.Is(err, monitoring.ErrReportKeyConflict) {
		return nil, status.Error(codes.AlreadyExists, "idempotency key is already used for a different STR")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "file suspicious activity report: %v", err)
	}
	return &compliancev1.FileSuspiciousActivityReportResponse{ReportId: r.ID, CaseId: r.CaseID, FiledAtUnix: r.FiledAt.Unix()}, nil
}
