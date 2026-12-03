// Package server is the internal gRPC surface of audit/v1: producers
// append, the back office queries and verifies. It is never exposed to the
// apps.
package server

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/audit/internal/audit"
	"github.com/borderless/backend/services/audit/internal/postgres"
)

// Page sizes for Query.
const (
	DefaultPageSize = 50
	MaxPageSize     = 500
)

// Server implements auditv1.AuditServiceServer.
type Server struct {
	auditv1.UnimplementedAuditServiceServer
	// Appender is where Append writes; the Store in production.
	Appender audit.Appender
	Store    *postgres.Store
	Now      func() time.Time
}

var _ auditv1.AuditServiceServer = (*Server)(nil)

// Append implements auditv1.AuditServiceServer.
func (s *Server) Append(ctx context.Context, req *auditv1.AppendRequest) (*auditv1.AppendResponse, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	e := audit.Normalize(fromProto(req.GetEntry()), now())
	if err := audit.Validate(e); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	r, created, err := s.Appender.Append(ctx, e)
	switch {
	case errors.Is(err, audit.ErrConflict):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "append: %v", err)
	}
	return &auditv1.AppendResponse{Record: toRecord(r), Created: created}, nil
}

// Query implements auditv1.AuditServiceServer.
func (s *Server) Query(ctx context.Context, req *auditv1.QueryRequest) (*auditv1.QueryResponse, error) {
	if req.GetActorId() != "" && req.GetActorType() == auditv1.ActorType_ACTOR_TYPE_UNSPECIFIED {
		return nil, status.Error(codes.InvalidArgument, "actor_id needs actor_type")
	}
	if req.GetTargetId() != "" && req.GetTargetType() == "" {
		return nil, status.Error(codes.InvalidArgument, "target_id needs target_type")
	}
	before, err := decodeCursor(req.GetPage().GetPageToken())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid page_token")
	}
	size := int(req.GetPage().GetPageSize())
	if size <= 0 {
		size = DefaultPageSize
	}
	size = min(size, MaxPageSize)

	f := postgres.Filter{
		ActorType: actorFromProto[req.GetActorType()], ActorID: req.GetActorId(),
		TargetType: req.GetTargetType(), TargetID: req.GetTargetId(), Action: req.GetAction(),
		BeforeSeq: before, Limit: size + 1,
	}
	if v := req.GetFromUnixMicros(); v != 0 {
		f.From = time.UnixMicro(v)
	}
	if v := req.GetToUnixMicros(); v != 0 {
		f.To = time.UnixMicro(v)
	}
	records, err := s.Store.Query(ctx, f)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "query: %v", err)
	}
	page := &commonv1.PageResponse{}
	if len(records) > size {
		records = records[:size]
		page.NextPageToken = encodeCursor(records[size-1].Seq)
	}
	out := make([]*auditv1.Record, len(records))
	for i, r := range records {
		out[i] = toRecord(r)
	}
	return &auditv1.QueryResponse{Records: out, Page: page}, nil
}

// VerifyChain implements auditv1.AuditServiceServer.
func (s *Server) VerifyChain(ctx context.Context, req *auditv1.VerifyChainRequest) (*auditv1.VerifyChainResponse, error) {
	from, to := req.GetFromSeq(), req.GetToSeq()
	if from < 0 || to < 0 || (to > 0 && from > to) {
		return nil, status.Error(codes.InvalidArgument, "from_seq and to_seq must be positions with from_seq <= to_seq")
	}
	check, err := s.Store.Verify(ctx, from, to)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "verify: %v", err)
	}
	resp := &auditv1.VerifyChainResponse{
		Ok: check.Broken == nil, Checked: check.Checked, LastSeq: check.LastSeq, LastHash: hex.EncodeToString(check.LastHash),
	}
	if b := check.Broken; b != nil {
		resp.FirstBroken = &auditv1.BrokenLink{Seq: b.Seq, RecordId: b.RecordID, Reason: b.Reason}
	}
	return resp, nil
}

// The cursor is the position of the last record returned; it is opaque to
// callers so its form can change.
func encodeCursor(seq int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte("seq:" + strconv.FormatInt(seq, 10)))
}

func decodeCursor(token string) (int64, error) {
	if token == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < 5 || string(raw[:4]) != "seq:" {
		return 0, errors.New("invalid cursor")
	}
	seq, err := strconv.ParseInt(string(raw[4:]), 10, 64)
	if err != nil || seq <= 0 {
		return 0, errors.New("invalid cursor")
	}
	return seq, nil
}

var actorFromProto = map[auditv1.ActorType]audit.ActorType{
	auditv1.ActorType_ACTOR_TYPE_USER:    audit.ActorUser,
	auditv1.ActorType_ACTOR_TYPE_STAFF:   audit.ActorStaff,
	auditv1.ActorType_ACTOR_TYPE_SYSTEM:  audit.ActorSystem,
	auditv1.ActorType_ACTOR_TYPE_SERVICE: audit.ActorService,
}

var outcomeFromProto = map[auditv1.Outcome]audit.Outcome{
	auditv1.Outcome_OUTCOME_SUCCEEDED: audit.Succeeded,
	auditv1.Outcome_OUTCOME_FAILED:    audit.Failed,
	auditv1.Outcome_OUTCOME_DENIED:    audit.Denied,
}

func invert[K, V comparable](m map[K]V) map[V]K {
	out := make(map[V]K, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}

var (
	actorToProto   = invert(actorFromProto)
	outcomeToProto = invert(outcomeFromProto)
)

// fromProto converts a wire entry; unknown enum values become empty and
// fail validation.
func fromProto(e *auditv1.Entry) audit.Entry {
	out := audit.Entry{
		ID: e.GetRecordId(), ActorType: actorFromProto[e.GetActorType()], ActorID: e.GetActorId(),
		Action: e.GetAction(), TargetType: e.GetTargetType(), TargetID: e.GetTargetId(), Reason: e.GetReason(),
		RequestID: e.GetRequestId(), TraceID: e.GetTraceId(), Simulated: e.GetSimulated(),
		Outcome: outcomeFromProto[e.GetOutcome()], Details: e.GetDetails(),
	}
	if v := e.GetOccurredAtUnixMicros(); v != 0 {
		out.OccurredAt = time.UnixMicro(v)
	}
	return out
}

func toRecord(r audit.Record) *auditv1.Record {
	return &auditv1.Record{
		Entry: &auditv1.Entry{
			RecordId: r.ID, OccurredAtUnixMicros: r.OccurredAt.UnixMicro(), ActorType: actorToProto[r.ActorType], ActorId: r.ActorID,
			Action: r.Action, TargetType: r.TargetType, TargetId: r.TargetID, Reason: r.Reason, RequestId: r.RequestID,
			TraceId: r.TraceID, Simulated: r.Simulated, Outcome: outcomeToProto[r.Outcome], Details: r.Details,
		},
		Seq: r.Seq, RecordedAtUnixMicros: r.RecordedAt.UnixMicro(),
		PrevHash: hex.EncodeToString(r.PrevHash), Hash: hex.EncodeToString(r.Hash),
	}
}
