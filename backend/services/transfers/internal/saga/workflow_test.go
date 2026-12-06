package saga

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

type workflowTestSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
	env *testsuite.TestWorkflowEnvironment
	a   *Activities
}

func (s *workflowTestSuite) SetupTest() {
	s.env = s.NewTestWorkflowEnvironment()
	s.a = nil
}

func (s *workflowTestSuite) AfterTest(_, _ string) {
	s.env.AssertExpectations(s.T())
}

func TestWorkflowTestSuite(t *testing.T) {
	suite.Run(t, new(workflowTestSuite))
}

var testInput = Input{TransferID: "t1", IdempotencyKey: "idem-1", QuoteID: "q1", RecipientID: "telebirr:+251911000000", UserID: "u1"}

func (s *workflowTestSuite) okQuote() {
	s.env.OnActivity(s.a.ReserveQuote, mock.Anything, mock.Anything).Return(testQuote(), nil)
}

func (s *workflowTestSuite) approved() {
	s.env.OnActivity(s.a.RunComplianceCheck, mock.Anything, mock.Anything, mock.Anything).Return(ComplianceCheck{}, nil)
}

func (s *workflowTestSuite) payInOK() {
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayIn, mock.Anything, mock.Anything, mock.Anything).Return(nil)
}

func (s *workflowTestSuite) run() State {
	s.env.ExecuteWorkflow(TransferWorkflow, testInput)
	s.True(s.env.IsWorkflowCompleted())
	var st State
	value, err := s.env.QueryWorkflow(QueryGetState)
	s.Require().NoError(err)
	s.Require().NoError(value.Get(&st))
	return st
}

func (s *workflowTestSuite) TestHappyPath_Completes() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).Return(PartnerResult{ID: "po1", Succeeded: true}, nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayout, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).Return(nil)

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.Equal(StatusCompleted, st.Status)
	s.Equal("Delivered", st.PlainLanguageStatus)
	s.False(st.HumanEscalationAvailable)
}

func (s *workflowTestSuite) TestQuoteUnavailable_FailsBeforeAnyMoneyMoves() {
	s.env.OnActivity(s.a.ReserveQuote, mock.Anything, mock.Anything).
		Return(Quote{}, temporal.NewNonRetryableApplicationError("expired", errTypeQuote, nil))
	// No compliance/pay-in mocks: calling any of them fails the test.

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Contains(st.PlainLanguageDetail, "No money was collected")
}

func (s *workflowTestSuite) TestComplianceHold_WaitsThenProceedsWhenCleared() {
	s.okQuote()
	s.env.OnActivity(s.a.RunComplianceCheck, mock.Anything, mock.Anything, mock.Anything).
		Return(ComplianceCheck{Held: true, HoldID: "h1", Reason: "quick review"}, nil)
	s.env.OnActivity(s.a.CheckHoldCleared, mock.Anything, "h1").Return(false, nil).Times(2)
	s.env.OnActivity(s.a.CheckHoldCleared, mock.Anything, "h1").Return(true, nil).Once()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).Return(PartnerResult{Succeeded: true}, nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayout, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).Return(nil)

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.Equal(StatusCompleted, st.Status)
	s.True(st.HumanEscalationAvailable, "a transfer that was ever held keeps the human-escalation affordance")
}

func (s *workflowTestSuite) TestComplianceHold_NeverCleared_FailsWithoutCollectingMoney() {
	s.okQuote()
	s.env.OnActivity(s.a.RunComplianceCheck, mock.Anything, mock.Anything, mock.Anything).
		Return(ComplianceCheck{Held: true, HoldID: "h1", Reason: "quick review"}, nil)
	s.env.OnActivity(s.a.CheckHoldCleared, mock.Anything, "h1").Return(false, nil)

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Contains(st.PlainLanguageDetail, "No money was collected")
}

func (s *workflowTestSuite) TestNotEnoughMoney_FailsBeforeAnythingMoves() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("poor", errTypeFunds, nil))
	// No release/reversal mocks: the wallet refused, so nothing left it.

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Equal("Not enough in your balance", st.PlainLanguageStatus)
	s.Contains(st.PlainLanguageDetail, "No money was taken")
}

func (s *workflowTestSuite) TestHoldRefusedForAnotherReason_NoCompensationNeeded() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("frozen", errTypePayIn, nil))

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Contains(st.PlainLanguageDetail, "No money was taken")
}

func (s *workflowTestSuite) TestPayoutFails_ReversesTheSettlementThenGivesTheMoneyBack() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).
		Return(PartnerResult{}, temporal.NewNonRetryableApplicationError("telebirr down", errTypePayout, nil))
	var order []string
	s.env.OnActivity(s.a.PostReversalLedgerEntry, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ Input, _ Quote) error { order = append(order, "reverse"); return nil }).Once()
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ Input, _ Quote) error { order = append(order, "release"); return nil }).Once()
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil).Once()

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Equal("Your money is back in your balance.", st.PlainLanguageDetail)
	s.True(st.HumanEscalationAvailable)
	s.Equal([]string{"reverse", "release"}, order, "the ledger reversal must come first: Release can only return what is in flight")
}

func (s *workflowTestSuite) TestLedgerPayInFails_ReleasesButHasNothingToReverse() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayIn, mock.Anything, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("ledger down", "LedgerDown", nil))
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	// No PostReversalLedgerEntry mock: nothing was booked, so reversing
	// would post entries that offset nothing.
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil).Once()

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
}

func (s *workflowTestSuite) TestCompensationItselfFails_SurfacedNotSwallowed() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).
		Return(PartnerResult{}, temporal.NewNonRetryableApplicationError("down", errTypePayout, nil))
	s.env.OnActivity(s.a.PostReversalLedgerEntry, mock.Anything, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("ledger down", "LedgerDown", errors.New("x")))
	// The reversal failed, so releasing would only be refused: it is not attempted.
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil)

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Contains(st.PlainLanguageDetail, "Our team has been alerted")
}

func (s *workflowTestSuite) TestRecipientPaid_BookingFails_NeverRefundsTheSender() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).Return(PartnerResult{Succeeded: true}, nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayout, mock.Anything, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("ledger down", "LedgerDown", nil))
	// No release/reversal mocks: the recipient has the money, so giving it
	// back to the sender too would create it twice.

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Equal("Your transfer was sent", st.PlainLanguageStatus)
	s.True(st.HumanEscalationAvailable)
}

func (s *workflowTestSuite) TestCompletionAnnouncementFailing_DoesNotFailTheTransfer() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).Return(PartnerResult{Succeeded: true}, nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayout, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("kafka down", "Kafka", nil))

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.Equal(StatusCompleted, st.Status)
}

// ---- cancelling ----

// cancelAt asks the saga to cancel `after` into the run and records the answer.
func (s *workflowTestSuite) cancelAt(after time.Duration) *CancelResult {
	result := &CancelResult{}
	s.env.RegisterDelayedCallback(func() {
		s.env.UpdateWorkflow(UpdateCancel, "cancel-1", &testsuite.TestUpdateCallback{
			OnAccept: func() {},
			OnReject: func(err error) { s.Fail("the cancel update was rejected", err.Error()) },
			OnComplete: func(success interface{}, err error) {
				s.NoError(err)
				if r, ok := success.(CancelResult); ok {
					*result = r
				}
			},
		}, "sender changed their mind")
	}, after)
	return result
}

func (s *workflowTestSuite) TestCancelDuringAComplianceHold_TakesNothingAndEndsCancelled() {
	s.okQuote()
	s.env.OnActivity(s.a.RunComplianceCheck, mock.Anything, mock.Anything, mock.Anything).
		Return(ComplianceCheck{Held: true, HoldID: "h1", Reason: "quick review"}, nil)
	s.env.OnActivity(s.a.CheckHoldCleared, mock.Anything, "h1").Return(false, nil)
	// No HoldFunds mock: nothing may be taken from a sender who cancelled.
	result := s.cancelAt(45 * time.Second)

	st := s.run()

	s.NoError(s.env.GetWorkflowError(), "a cancel is not a failure")
	s.True(result.Accepted)
	s.Equal(StatusCancelled, st.Status)
	s.Equal("No money was taken.", st.PlainLanguageDetail)
}

func (s *workflowTestSuite) TestCancelWhileTheMoneyIsBeingHeld_GivesItBack() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).After(10 * time.Second).Return(nil)
	// The settlement was never posted, so there is nothing to reverse.
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil)
	result := s.cancelAt(5 * time.Second)

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.True(result.Accepted)
	s.Equal(StatusRefunded, st.Status)
	s.Equal("Your money is back in your balance.", st.PlainLanguageDetail)
}

func (s *workflowTestSuite) TestCancelAfterTheHoldWasSettled_ReversesThenReleases() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayIn, mock.Anything, mock.Anything, mock.Anything).After(10 * time.Second).Return(nil)
	var order []string
	s.env.OnActivity(s.a.PostReversalLedgerEntry, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ Input, _ Quote) error { order = append(order, "reverse"); return nil }).Once()
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ Input, _ Quote) error { order = append(order, "release"); return nil }).Once()
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil)
	result := s.cancelAt(5 * time.Second)

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.True(result.Accepted)
	s.Equal(StatusRefunded, st.Status)
	s.Equal([]string{"reverse", "release"}, order)
}

func (s *workflowTestSuite) TestCancelOnceThePayoutHasStarted_IsRefusedAndTheTransferCompletes() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).After(10*time.Second).Return(PartnerResult{Succeeded: true}, nil)
	s.env.OnActivity(s.a.PostLedgerEntryPayout, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	s.env.OnActivity(s.a.EmitTransferCompletedEvent, mock.Anything, mock.Anything).Return(nil)
	// No release/reversal mocks: the recipient is being paid, so nothing may be taken back.
	result := s.cancelAt(5 * time.Second)

	st := s.run()

	s.NoError(s.env.GetWorkflowError())
	s.False(result.Accepted)
	s.Equal(ReasonPayoutStarted, result.Reason)
	s.Equal(StatusCompleted, st.Status)
}

func (s *workflowTestSuite) TestAskingTwiceToCancelIsFine() {
	s.okQuote()
	s.approved()
	s.env.OnActivity(s.a.HoldFunds, mock.Anything, mock.Anything, mock.Anything).After(10 * time.Second).Return(nil)
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil)
	first, second := s.cancelAt(3*time.Second), s.cancelAt(6*time.Second)

	st := s.run()

	s.True(first.Accepted)
	s.True(second.Accepted)
	s.Equal(StatusRefunded, st.Status)
}

func (s *workflowTestSuite) TestComplianceRefuses_FailsBeforeAnyMoneyMoves() {
	s.okQuote()
	s.env.OnActivity(s.a.RunComplianceCheck, mock.Anything, mock.Anything, mock.Anything).
		Return(ComplianceCheck{Refused: true, RefusalCode: "TFR_PAYER_NOT_VERIFIED", Reason: "Please finish verifying your identity before you send money."}, nil)
	// No pay-in mocks: taking money for a refused transfer fails the test.

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Equal("We can't send this yet", st.PlainLanguageStatus)
	s.Equal("Please finish verifying your identity before you send money.", st.PlainLanguageDetail)
	s.False(st.HumanEscalationAvailable)
}

func (s *workflowTestSuite) TestPayoutNeedsMoreInformation_GivesTheMoneyBack() {
	s.okQuote()
	s.approved()
	s.payInOK()
	s.env.OnActivity(s.a.InitiatePayout, mock.Anything, mock.Anything, mock.Anything).
		Return(PartnerResult{}, temporal.NewNonRetryableApplicationError("needs more information", errTypeMissingInfo, nil))
	s.env.OnActivity(s.a.PostReversalLedgerEntry, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	s.env.OnActivity(s.a.ReleaseFunds, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	s.env.OnActivity(s.a.EmitTransferFailedEvent, mock.Anything, mock.Anything).Return(nil).Once()

	st := s.run()

	s.Error(s.env.GetWorkflowError())
	s.Equal(StatusFailed, st.Status)
	s.Equal("Your money is back in your balance.", st.PlainLanguageDetail)
}
