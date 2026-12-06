package clients

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
)

type fakeAuditClient struct {
	auditv1.AuditServiceClient
	errs []error
	ids  []string
}

func (f *fakeAuditClient) Append(_ context.Context, in *auditv1.AppendRequest, _ ...grpc.CallOption) (*auditv1.AppendResponse, error) {
	f.ids = append(f.ids, in.GetEntry().GetRecordId())
	if len(f.errs) == 0 {
		return &auditv1.AppendResponse{}, nil
	}
	err := f.errs[0]
	f.errs = f.errs[1:]
	return nil, err
}

func TestAudit_RetriesTransientFailuresWithTheSameID(t *testing.T) {
	f := &fakeAuditClient{errs: []error{status.Error(codes.Unavailable, "down"), status.Error(codes.DeadlineExceeded, "slow")}}
	a := Audit{Client: f, Backoff: []time.Duration{0, 0}}
	if err := a.Record(context.Background(), &auditv1.Entry{RecordId: "r-1"}); err != nil {
		t.Fatalf("Record() = %v", err)
	}
	if len(f.ids) != 3 || f.ids[0] != "r-1" || f.ids[2] != "r-1" {
		t.Fatalf("attempts = %v, want three with the same id", f.ids)
	}
}

func TestAudit_GivesUp(t *testing.T) {
	down := status.Error(codes.Unavailable, "down")
	f := &fakeAuditClient{errs: []error{down, down, down, down}}
	if err := (Audit{Client: f, Backoff: []time.Duration{0, 0}}).Record(context.Background(), &auditv1.Entry{}); status.Code(err) != codes.Unavailable || len(f.ids) != 3 {
		t.Fatalf("Record() = %v after %d attempts, want Unavailable after 3", err, len(f.ids))
	}
	f = &fakeAuditClient{errs: []error{status.Error(codes.InvalidArgument, "bad")}}
	if err := (Audit{Client: f}).Record(context.Background(), &auditv1.Entry{}); status.Code(err) != codes.InvalidArgument || len(f.ids) != 1 {
		t.Fatalf("Record() = %v after %d attempts, want InvalidArgument without retrying", err, len(f.ids))
	}
}
