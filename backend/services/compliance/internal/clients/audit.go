// Package clients adapts other services' gRPC APIs to the interfaces the
// compliance domain needs.
package clients

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	auditv1 "github.com/borderless/backend/gen/go/audit/v1"
)

// Audit writes records to the audit service. A transient failure is
// retried with the same record ID, which the audit service treats as one
// record however many attempts reach it.
type Audit struct {
	Client auditv1.AuditServiceClient
	// Backoff before each retry; default 100ms then 400ms.
	Backoff []time.Duration
}

// Record appends e, retrying transient failures; e.RecordId must be set.
func (a Audit) Record(ctx context.Context, e *auditv1.Entry) error {
	backoff := a.Backoff
	if backoff == nil {
		backoff = []time.Duration{100 * time.Millisecond, 400 * time.Millisecond}
	}
	for attempt := 0; ; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, err := a.Client.Append(callCtx, &auditv1.AppendRequest{Entry: e})
		cancel()
		if err == nil || !transient(err) || attempt >= len(backoff) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(backoff[attempt]):
		}
	}
}

func transient(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Aborted:
		return true
	}
	return false
}
