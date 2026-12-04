package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	"github.com/borderless/backend/services/audit/internal/audit"
	"github.com/borderless/backend/services/audit/internal/postgres"
	"github.com/borderless/backend/services/audit/internal/testdb"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

type fakeAppender struct {
	got []audit.Entry
	err error
}

func (f *fakeAppender) Append(_ context.Context, e audit.Entry) (audit.Record, bool, error) {
	f.got = append(f.got, e)
	return audit.Record{Entry: e, Seq: int64(len(f.got)), PrevHash: audit.GenesisHash, Hash: audit.Hash(audit.Record{Entry: e})}, f.err == nil, f.err
}

func wireEntry() *auditv1.Entry {
	return &auditv1.Entry{
		RecordId: uuid.Must(uuid.NewV7()).String(), ActorType: auditv1.ActorType_ACTOR_TYPE_STAFF, ActorId: "ops@borderless",
		Action: "reconciliation.exception.resolved", TargetType: "reconciliation_item", TargetId: "item-1",
		Reason: "partner confirmed", Simulated: true, Outcome: auditv1.Outcome_OUTCOME_SUCCEEDED,
		Details: map[string]string{"run_id": "r-1"},
	}
}

func TestAppend(t *testing.T) {
	f := &fakeAppender{}
	s := &Server{Appender: f, Now: func() time.Time { return now }}
	resp, err := s.Append(context.Background(), &auditv1.AppendRequest{Entry: wireEntry()})
	if err != nil {
		t.Fatal(err)
	}
	got := f.got[0]
	if !got.OccurredAt.Equal(now) || got.ActorType != audit.ActorStaff || got.Outcome != audit.Succeeded || !got.Simulated {
		t.Errorf("appended %+v", got)
	}
	e := resp.GetRecord().GetEntry()
	if !resp.GetCreated() || e.GetActorType() != auditv1.ActorType_ACTOR_TYPE_STAFF || e.GetOutcome() != auditv1.Outcome_OUTCOME_SUCCEEDED ||
		e.GetOccurredAtUnixMicros() != now.UnixMicro() || len(resp.GetRecord().GetPrevHash()) != 64 {
		t.Errorf("response %+v", resp)
	}

	for name, mutate := range map[string]func(*auditv1.Entry){
		"no id":         func(e *auditv1.Entry) { e.RecordId = "" },
		"no actor type": func(e *auditv1.Entry) { e.ActorType = auditv1.ActorType_ACTOR_TYPE_UNSPECIFIED },
		"no outcome":    func(e *auditv1.Entry) { e.Outcome = 99 },
		"pii in details": func(e *auditv1.Entry) {
			e.Details = map[string]string{"recipient_iban": "ET00..."}
		},
	} {
		e := wireEntry()
		mutate(e)
		if _, err := s.Append(context.Background(), &auditv1.AppendRequest{Entry: e}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}

	f.err = audit.ErrConflict
	if _, err := s.Append(context.Background(), &auditv1.AppendRequest{Entry: wireEntry()}); status.Code(err) != codes.AlreadyExists {
		t.Errorf("conflict: err = %v, want AlreadyExists", err)
	}
}

func TestCursor(t *testing.T) {
	if seq, err := decodeCursor(encodeCursor(42)); err != nil || seq != 42 {
		t.Fatalf("round trip = %d, %v", seq, err)
	}
	for _, bad := range []string{"x", encodeCursor(0), "c2VxOg", "c2VxOmFi"} {
		if _, err := decodeCursor(bad); err == nil {
			t.Errorf("decodeCursor(%q) accepted", bad)
		}
	}
}

func TestQueryAndVerifyChain(t *testing.T) {
	_, pool := testdb.New(t)
	store := &postgres.Store{Pool: pool}
	s := &Server{Appender: store, Store: store}
	ctx := context.Background()
	for range 5 {
		if _, err := s.Append(ctx, &auditv1.AppendRequest{Entry: wireEntry()}); err != nil {
			t.Fatal(err)
		}
	}

	var seqs []int64
	token := ""
	for {
		resp, err := s.Query(ctx, &auditv1.QueryRequest{
			ActorType: auditv1.ActorType_ACTOR_TYPE_STAFF, ActorId: "ops@borderless",
			Page: &commonv1.PageRequest{PageToken: token, PageSize: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range resp.GetRecords() {
			seqs = append(seqs, r.GetSeq())
		}
		if token = resp.GetPage().GetNextPageToken(); token == "" {
			break
		}
	}
	if len(seqs) != 5 || seqs[0] != 5 || seqs[4] != 1 {
		t.Errorf("paged seqs = %v, want 5..1", seqs)
	}
	if _, err := s.Query(ctx, &auditv1.QueryRequest{ActorId: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("actor_id without type: %v", err)
	}

	v, err := s.VerifyChain(ctx, &auditv1.VerifyChainRequest{})
	if err != nil || !v.GetOk() || v.GetChecked() != 5 || v.GetLastSeq() != 5 || v.GetFirstBroken() != nil {
		t.Fatalf("VerifyChain() = %+v, %v", v, err)
	}
	if _, err := s.VerifyChain(ctx, &auditv1.VerifyChainRequest{FromSeq: 4, ToSeq: 2}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("inverted range: %v", err)
	}
}
