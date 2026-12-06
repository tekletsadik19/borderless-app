package server

import (
	"testing"

	tfrv1 "github.com/borderless/backend/gen/go/tfr/v1"
	"github.com/borderless/backend/libs/adapters"
	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/partner-adapters/internal/simulated"
)

func TestTravelInfo_MapsEveryField(t *testing.T) {
	in := &tfrv1.TravelInformation{
		Band: tfrv1.Band_BAND_AT_OR_ABOVE_THRESHOLD, PayerName: "Selam Tesfaye", PayerCustomerId: "u1", PayerAccount: "wallet:u1",
		PayerDateOfBirth: "1990-04-02", PayerCountry: "NL", PayerIdentityVerified: true, PayeeName: "Almaz", PayeeAccount: "telebirr:9",
	}
	want := tfr.Info{
		PayerName: "Selam Tesfaye", PayerCustomerID: "u1", PayerAccount: "wallet:u1", PayerDateOfBirth: "1990-04-02",
		PayerCountry: "NL", PayerIdentityVerified: true, PayeeName: "Almaz", PayeeAccount: "telebirr:9",
	}
	if got := travelInfo(in); got == nil || *got != want {
		t.Fatalf("travelInfo = %+v", got)
	}
	if travelBand(in) != tfr.BandAtOrAboveThreshold {
		t.Fatal("band not mapped")
	}
}

// No information, or an unspecified band, must reach the partner as such
// (so it is refused), never as an empty-but-valid record.
func TestTravelInfo_AbsentStaysAbsent(t *testing.T) {
	if travelInfo(nil) != nil || travelBand(nil) != 0 {
		t.Fatal("absent travel information must stay absent")
	}
	if travelBand(&tfrv1.TravelInformation{}) != 0 {
		t.Fatal("an unspecified band must not become a real one")
	}
}

func TestFailureCodes(t *testing.T) {
	if got := failureReason(simulated.ErrMissingInformation); got != adapters.FailureMissingInformation {
		t.Fatalf("failureReason = %q", got)
	}
	if failureCode(adapters.FailureMissingInformation) != adapters.FailureMissingInformation || failureCode("DECLINED") != "" {
		t.Fatal("failureCode must flag only missing information")
	}
}
