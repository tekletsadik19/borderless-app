package server

import (
	"context"
	"testing"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	compliancev1 "github.com/borderless/backend/gen/go/compliance/v1"
)

func TestCheckTransfer_RefusesPayoutWithoutAuthenticatedDeviceContext(t *testing.T) {
	s := &Server{}
	got, err := s.CheckTransfer(context.Background(), &compliancev1.CheckTransferRequest{
		TransferId:   "transfer-1",
		UserId:       "user-1",
		Amount:       &commonv1.Money{MinorUnits: 1000, CurrencyCode: "EUR"},
		PayeeAccount: "telebirr:+251900000000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetOutcome() != compliancev1.Outcome_OUTCOME_REFUSED || got.GetRefusalCode() != "FRAUD_DEVICE_CONTEXT_UNAVAILABLE" {
		t.Fatalf("response = %+v, want a fail-closed fraud refusal", got)
	}
}
