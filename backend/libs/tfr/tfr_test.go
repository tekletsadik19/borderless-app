package tfr

import (
	"errors"
	"reflect"
	"testing"
)

func complete() Info {
	return Info{
		PayerName: "Abebe Bekele", PayerCustomerID: "u1", PayerAccount: "wallet:u1",
		PayerDateOfBirth: "1990-04-05", PayerCountry: "DE", PayerIdentityVerified: true,
		PayeeName: "Almaz Tadesse", PayeeAccount: "telebirr:911000000",
	}
}

func TestBandOf(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  Band
	}{
		{99_999, "EUR", BandBelowThreshold},
		{99_999, "eur", BandBelowThreshold},
		{100_000, "EUR", BandAtOrAboveThreshold},
		{100_001, "EUR", BandAtOrAboveThreshold},
		{1, "USD", BandAtOrAboveThreshold}, // other currency: stricter band
		{0, "", BandAtOrAboveThreshold},
	} {
		if got := BandOf(c.minor, c.cur); got != c.want {
			t.Errorf("BandOf(%d,%q) = %v, want %v", c.minor, c.cur, got, c.want)
		}
	}
}

func TestMissingByBand(t *testing.T) {
	below := complete()
	below.PayerDateOfBirth, below.PayerCountry = "", ""
	if m := Missing(BandBelowThreshold, below); len(m) != 0 {
		t.Fatalf("below threshold needs no DOB/country, missing %v", m)
	}
	if got, want := Missing(BandAtOrAboveThreshold, below), []string{FieldPayerCountry, FieldPayerDateOfBirth}; !reflect.DeepEqual(got, want) {
		t.Fatalf("at/above missing = %v, want %v", got, want)
	}
	if m := Missing(BandAtOrAboveThreshold, complete()); len(m) != 0 {
		t.Fatalf("complete info reported missing %v", m)
	}
}

func TestMissingEachRequiredField(t *testing.T) {
	for field, mutate := range map[string]func(*Info){
		FieldPayerName:        func(i *Info) { i.PayerName = " " },
		FieldPayerCustomerID:  func(i *Info) { i.PayerCustomerID = "" },
		FieldPayerAccount:     func(i *Info) { i.PayerAccount = "" },
		FieldPayeeName:        func(i *Info) { i.PayeeName = "" },
		FieldPayeeAccount:     func(i *Info) { i.PayeeAccount = "" },
		FieldPayerDateOfBirth: func(i *Info) { i.PayerDateOfBirth = "05/04/1990" },
		FieldPayerCountry:     func(i *Info) { i.PayerCountry = "Germany" },
	} {
		i := complete()
		mutate(&i)
		if got := Missing(BandAtOrAboveThreshold, i); !reflect.DeepEqual(got, []string{field}) {
			t.Errorf("%s: Missing = %v", field, got)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(BandAtOrAboveThreshold, complete()); err != nil {
		t.Fatal(err)
	}
	i := complete()
	i.PayerIdentityVerified = false
	if err := Validate(BandBelowThreshold, i); !errors.Is(err, ErrPayerNotVerified) {
		t.Fatalf("unverified payer: %v", err)
	}
	i = complete()
	i.PayeeName = ""
	if err := Validate(BandBelowThreshold, i); err == nil || errors.Is(err, ErrPayerNotVerified) {
		t.Fatalf("missing payee name: %v", err)
	}
}
