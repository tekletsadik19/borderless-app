package saga

import (
	"context"
	"testing"
)

type fakeCompliance struct{ recipientID, recipientName string }

func (f *fakeCompliance) CheckTransfer(_ context.Context, _, _ string, _ Money, recipientID, recipientName string) (ComplianceCheck, error) {
	f.recipientID, f.recipientName = recipientID, recipientName
	return ComplianceCheck{}, nil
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
