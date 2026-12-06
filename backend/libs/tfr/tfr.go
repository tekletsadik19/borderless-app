// Package tfr holds the rules of the EU Transfer of Funds Regulation
// (2023/1113) that decide what payer and payee information must travel
// with a transfer. They live here, once, so the compliance check that
// records the information and the partner that receives it cannot drift
// apart.
//
// Borderless sends from the EU to a third country, so Art. 4 applies:
// the payer's name, account and one further identifier, and the payee's
// name and account, accompany every transfer whatever its amount. At or
// above EUR 1,000 we also send the payer's date of birth and country of
// residence, and the payer's identity must have been verified (Art. 5-7).
//
// NOTE FOR COMPLIANCE: the threshold, the band contents and the "one
// further identifier" choice (customer ID) are our reading of the text.
// The compliance owner must confirm them before real money moves (#69).
package tfr

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ThresholdMinorUnits is EUR 1,000.00: the band boundary.
const ThresholdMinorUnits int64 = 100_000

// ThresholdCurrency is the currency the threshold is stated in. An amount
// in any other currency is treated as at or above the threshold: the
// stricter band, never the looser.
const ThresholdCurrency = "EUR"

// Band is the information tier of a transfer.
type Band int

// Bands.
const (
	BandBelowThreshold Band = iota + 1
	BandAtOrAboveThreshold
)

func (b Band) String() string {
	switch b {
	case BandBelowThreshold:
		return "BELOW_THRESHOLD"
	case BandAtOrAboveThreshold:
		return "AT_OR_ABOVE_THRESHOLD"
	}
	return "UNKNOWN"
}

// BandOf returns the band for a send amount. It is the only place the
// threshold is applied.
func BandOf(amountMinorUnits int64, currency string) Band {
	if strings.EqualFold(currency, ThresholdCurrency) && amountMinorUnits < ThresholdMinorUnits {
		return BandBelowThreshold
	}
	return BandAtOrAboveThreshold
}

// Info is the payer and payee information of one transfer.
type Info struct {
	PayerName       string
	PayerCustomerID string
	PayerAccount    string
	// PayerDateOfBirth is "YYYY-MM-DD".
	PayerDateOfBirth string
	// PayerCountry is ISO 3166-1 alpha-2.
	PayerCountry          string
	PayerIdentityVerified bool

	PayeeName    string
	PayeeAccount string
}

// Field names, stable: they appear in refusal reasons and logs (never the values).
const (
	FieldPayerName        = "payer_name"
	FieldPayerCustomerID  = "payer_customer_id"
	FieldPayerAccount     = "payer_account"
	FieldPayerDateOfBirth = "payer_date_of_birth"
	FieldPayerCountry     = "payer_country"
	FieldPayeeName        = "payee_name"
	FieldPayeeAccount     = "payee_account"
)

// Missing returns the required fields that are empty or malformed for the
// band, sorted. Empty means the information is complete.
func Missing(band Band, i Info) []string {
	var out []string
	need := func(field, value string) {
		if strings.TrimSpace(value) == "" {
			out = append(out, field)
		}
	}
	need(FieldPayerName, i.PayerName)
	need(FieldPayerCustomerID, i.PayerCustomerID)
	need(FieldPayerAccount, i.PayerAccount)
	need(FieldPayeeName, i.PayeeName)
	need(FieldPayeeAccount, i.PayeeAccount)
	if band == BandAtOrAboveThreshold {
		if _, err := time.Parse("2006-01-02", i.PayerDateOfBirth); err != nil {
			out = append(out, FieldPayerDateOfBirth)
		}
		if !validCountry(i.PayerCountry) {
			out = append(out, FieldPayerCountry)
		}
	}
	sort.Strings(out)
	return out
}

// RequiresVerifiedPayer reports whether the payer's identity must be
// verified for the band. Borderless verifies every sender before their
// first transfer, so in practice it applies to both bands; the band
// parameter keeps the rule where the regulation puts it.
func RequiresVerifiedPayer(Band) bool { return true }

// Validate returns an error naming the missing fields (never values), or
// nil when the information is complete for the band.
func Validate(band Band, i Info) error {
	if m := Missing(band, i); len(m) > 0 {
		return fmt.Errorf("tfr: missing %s", strings.Join(m, ", "))
	}
	if RequiresVerifiedPayer(band) && !i.PayerIdentityVerified {
		return ErrPayerNotVerified
	}
	return nil
}

// ErrPayerNotVerified means the payer's identity has not been verified.
var ErrPayerNotVerified = fmt.Errorf("tfr: payer identity is not verified")

func validCountry(c string) bool {
	if len(c) != 2 {
		return false
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
