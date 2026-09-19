package saga

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/testsuite"
)

type workflowTestSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
	env *testsuite.TestWorkflowEnvironment
}

func (s *workflowTestSuite) SetupTest() {
	s.env = s.NewTestWorkflowEnvironment()
}

func (s *workflowTestSuite) AfterTest(_, _ string) {
	s.env.AssertExpectations(s.T())
}

func TestWorkflowTestSuite(t *testing.T) {
	suite.Run(t, new(workflowTestSuite))
}

func (s *workflowTestSuite) TestTransferWorkflow_AllStepsSucceed_Completes() {
	var a *Activities
	s.env.OnActivity(a.ReserveQuote, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.RunComplianceCheck, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.InitiatePayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostLedgerEntryPayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.InitiatePayout, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostLedgerEntryPayout, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).Return(nil)

	s.env.ExecuteWorkflow(TransferWorkflow, Input{TransferID: "t1", IdempotencyKey: "idem-1"})

	s.True(s.env.IsWorkflowCompleted())
	s.NoError(s.env.GetWorkflowError())

	var state State
	s.Require().NoError(s.env.GetWorkflowResult(&state))
	s.Equal(StatusCompleted, state.Status)
	s.Equal("Delivered", state.PlainLanguageStatus)
	s.True(state.HumanEscalationAvailable)
}

func (s *workflowTestSuite) TestTransferWorkflow_FailsBeforePayIn_NoCompensation() {
	var a *Activities
	s.env.OnActivity(a.ReserveQuote, mock.Anything, mock.Anything).Return(nil)
	wantErr := errors.New("compliance service unavailable")
	s.env.OnActivity(a.RunComplianceCheck, mock.Anything, mock.Anything).Return(wantErr)
	// No InitiatePayIn or later mocks: they must not be called, since
	// no money was ever collected — the point of this test.

	s.env.ExecuteWorkflow(TransferWorkflow, Input{TransferID: "t2", IdempotencyKey: "idem-2"})

	s.True(s.env.IsWorkflowCompleted())
	s.Error(s.env.GetWorkflowError())
}

func (s *workflowTestSuite) TestTransferWorkflow_FailsAfterPayIn_RunsCompensation() {
	var a *Activities
	s.env.OnActivity(a.ReserveQuote, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.RunComplianceCheck, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.InitiatePayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostLedgerEntryPayIn, mock.Anything, mock.Anything).Return(nil)

	wantErr := errors.New("telebirr unreachable")
	s.env.OnActivity(a.InitiatePayout, mock.Anything, mock.Anything).Return(wantErr)

	// Compensation path must run once pay-in has settled.
	s.env.OnActivity(a.RefundPayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostReversalLedgerEntry, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil)

	s.env.ExecuteWorkflow(TransferWorkflow, Input{TransferID: "t3", IdempotencyKey: "idem-3"})

	s.True(s.env.IsWorkflowCompleted())
	s.Error(s.env.GetWorkflowError())
}

func (s *workflowTestSuite) TestTransferWorkflow_QueryReflectsProgress() {
	var a *Activities
	s.env.OnActivity(a.ReserveQuote, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.RunComplianceCheck, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.InitiatePayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostLedgerEntryPayIn, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.InitiatePayout, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.PostLedgerEntryPayout, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).Return(nil)

	s.env.ExecuteWorkflow(TransferWorkflow, Input{TransferID: "t4", IdempotencyKey: "idem-4"})

	value, err := s.env.QueryWorkflow(QueryGetState)
	s.Require().NoError(err)

	var state State
	s.Require().NoError(value.Get(&state))
	s.Equal(StatusCompleted, state.Status)
}
