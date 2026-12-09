package saga

import (
	"context"
	"testing"
)

type fakeCompliance struct {
	recipientID, recipientName, payeeAccount string
	check                                    ComplianceCheck
	travel                                   TravelInformation
	travelErr                                error
}

func (f *fakeCompliance) CheckTransfer(_ context.Context, _, _, _, _ string, _ Money, recipientID, recipientName, payeeAccount string) (ComplianceCheck, error) {
	f.recipientID, f.recipientName, f.payeeAccount = recipientID, recipientName, payeeAccount
	return f.check, nil
}

func (f *fakeCompliance) GetTravelInformation(context.Context, string) (TravelInformation, error) {
	return f.travel, f.travelErr
}

func (f *fakeCompliance) HoldCleared(context.Context, string) (bool, error) { return true, nil }

// Compliance screens the beneficiary, so the check carries the saved
// recipient and the name the partner had on record.
func TestRunComplianceCheck_PassesTheBeneficiary(t *testing.T) {
	c := &fakeCompliance{}
	in := testInput
	in.SavedRecipientID, in.RecipientName = "rec-1", "Tigist Alemu"
	if _, err := (&Activities{Compliance: c}).RunComplianceCheck(context.Background(), in, testQuote()); err != nil {
		t.Fatal(err)
	}
	if c.recipientID != "rec-1" || c.recipientName != "Tigist Alemu" {
		t.Fatalf("compliance got %q %q", c.recipientID, c.recipientName)
	}
}

// The payout account travels with the check, so compliance can record the
// payee information the regulation requires.
func TestRunComplianceCheck_PassesThePayoutAccount(t *testing.T) {
	c := &fakeCompliance{}
	if _, err := (&Activities{Compliance: c}).RunComplianceCheck(context.Background(), testInput, testQuote()); err != nil {
		t.Fatal(err)
	}
	if c.payeeAccount != "telebirr:+251911000000" {
		t.Fatalf("payee account = %q", c.payeeAccount)
	}
}
