package stuck

import (
	"context"
	"errors"
	"fmt"
	"io"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"

	"github.com/borderless/backend/services/transfers/internal/saga"
)

// TemporalSource lists running TransferWorkflow executions from Temporal.
type TemporalSource struct {
	Client client.Client
}

var _ Source = TemporalSource{}

// Running implements Source.
func (s TemporalSource) Running(ctx context.Context, limit int) ([]Execution, error) {
	var out []Execution
	var token []byte
	for len(out) < limit {
		res, err := s.Client.ListWorkflow(ctx, &workflowservice.ListWorkflowExecutionsRequest{
			Query:         `WorkflowType = "TransferWorkflow" AND ExecutionStatus = "Running"`,
			PageSize:      100,
			NextPageToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, e := range res.GetExecutions() {
			ex, err := s.describe(ctx, e.GetExecution().GetWorkflowId(), e.GetExecution().GetRunId())
			if err != nil {
				continue // it ended or cannot be read right now: skip, the next scan tries again
			}
			out = append(out, ex)
			if len(out) >= limit {
				break
			}
		}
		token = res.GetNextPageToken()
		if len(token) == 0 {
			break
		}
	}
	return out, nil
}

func (s TemporalSource) describe(ctx context.Context, workflowID, runID string) (Execution, error) {
	v, err := s.Client.QueryWorkflow(ctx, workflowID, runID, saga.QueryGetState)
	if err != nil {
		return Execution{}, err
	}
	var st saga.State
	if err := v.Get(&st); err != nil {
		return Execution{}, err
	}
	ex := Execution{TransferID: workflowID, Status: st.Status}

	it := s.Client.GetWorkflowHistory(ctx, workflowID, runID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	first := true
	for it.HasNext() {
		ev, err := it.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Execution{}, fmt.Errorf("history: %w", err)
		}
		if first {
			first = false
			if attrs := ev.GetWorkflowExecutionStartedEventAttributes(); attrs != nil {
				var in saga.Input
				if err := converter.GetDefaultDataConverter().FromPayloads(attrs.GetInput(), &in); err == nil {
					ex.UserID = in.UserID
				}
			}
		}
		ex.StepStartedAt = ev.GetEventTime().AsTime()
	}
	if ex.StepStartedAt.IsZero() {
		return Execution{}, errors.New("empty history")
	}
	return ex, nil
}
