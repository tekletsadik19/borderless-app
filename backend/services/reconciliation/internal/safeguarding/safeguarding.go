// Package safeguarding proves every day that customer money is fully
// safeguarded: what we owe customers (their wallet and in-flight
// balances in the ledger) must be covered by the safeguarding account's
// closing balance at the bank.
//
// The bank's side comes from its ISO 20022 camt.053 end-of-day statement,
// the format EU banks deliver over SFTP or EBICS. A shortfall must be
// fixed the same day; an excess beyond a small tolerance means the firm's
// own money is sitting with customer money, which is not allowed either.
package safeguarding

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Balance is one account's closing booked balance on a statement.
type Balance struct {
	IBAN      string
	Currency  string
	ValueDate time.Time // UTC midnight
	Minor     int64     // signed: a debit closing balance is negative
}

// camt.053 subset. encoding/xml matches local names, so every camt.053
// version (.001.02 … .001.13) parses the same way.
type document struct {
	Statements []statement `xml:"BkToCstmrStmt>Stmt"`
}

type statement struct {
	IBAN     string    `xml:"Acct>Id>IBAN"`
	Currency string    `xml:"Acct>Ccy"`
	Balances []balance `xml:"Bal"`
}

type balance struct {
	Code   string `xml:"Tp>CdOrPrtry>Cd"`
	Amount struct {
		Currency string `xml:"Ccy,attr"`
		Value    string `xml:",chardata"`
	} `xml:"Amt"`
	Indicator string `xml:"CdtDbtInd"`
	Date      string `xml:"Dt>Dt"`
	DateTime  string `xml:"Dt>DtTm"`
}

// ErrNoClosingBalance means a statement carried no closing booked balance.
var ErrNoClosingBalance = errors.New("safeguarding: statement has no closing booked balance (CLBD)")

// ParseCamt053 returns the closing booked balance (CLBD) of every account
// statement in a camt.053 document.
func ParseCamt053(raw []byte) ([]Balance, error) {
	var doc document
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("safeguarding: parse camt.053: %w", err)
	}
	if len(doc.Statements) == 0 {
		return nil, errors.New("safeguarding: no statements in document")
	}
	var out []Balance
	for _, st := range doc.Statements {
		found := false
		for _, b := range st.Balances {
			if b.Code != "CLBD" {
				continue
			}
			found = true
			cur := b.Amount.Currency
			if cur == "" {
				cur = st.Currency
			}
			minor, err := ToMinor(b.Amount.Value, cur)
			if err != nil {
				return nil, err
			}
			switch b.Indicator {
			case "CRDT":
			case "DBIT":
				minor = -minor
			default:
				return nil, fmt.Errorf("safeguarding: unknown CdtDbtInd %q", b.Indicator)
			}
			day, err := parseDate(b.Date, b.DateTime)
			if err != nil {
				return nil, err
			}
			out = append(out, Balance{IBAN: strings.ReplaceAll(st.IBAN, " ", ""), Currency: cur, ValueDate: day, Minor: minor})
		}
		if !found {
			return nil, ErrNoClosingBalance
		}
	}
	return out, nil
}

func parseDate(date, dateTime string) (time.Time, error) {
	if date != "" {
		d, err := time.Parse(time.DateOnly, strings.TrimSpace(date))
		if err != nil {
			return time.Time{}, fmt.Errorf("safeguarding: bad balance date %q", date)
		}
		return d, nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(dateTime))
	if err != nil {
		return time.Time{}, fmt.Errorf("safeguarding: bad balance date-time %q", dateTime)
	}
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}

// exponents are ISO 4217 minor-unit exponents for the currencies we hold.
var exponents = map[string]int{"EUR": 2, "USD": 2, "GBP": 2, "SEK": 2, "CHF": 2, "ETB": 2}

// ToMinor converts a decimal amount ("12345.6") to minor units, refusing
// more decimals than the currency has (no silent rounding of money).
func ToMinor(value, currency string) (int64, error) {
	exp, ok := exponents[currency]
	if !ok {
		return 0, fmt.Errorf("safeguarding: unsupported currency %q", currency)
	}
	value = strings.TrimSpace(value)
	whole, frac, _ := strings.Cut(value, ".")
	if whole == "" || len(frac) > exp || strings.HasPrefix(value, "-") {
		return 0, fmt.Errorf("safeguarding: bad amount %q for %s", value, currency)
	}
	frac += strings.Repeat("0", exp-len(frac))
	var n int64
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("safeguarding: bad amount %q", value)
		}
		if n > (1<<62)/10 {
			return 0, fmt.Errorf("safeguarding: amount %q too large", value)
		}
		n = n*10 + int64(c-'0')
	}
	return n, nil
}

// Outcome of a daily check.
type Outcome string

// Outcomes.
const (
	OK          Outcome = "OK"
	Shortfall   Outcome = "SHORTFALL"
	Excess      Outcome = "EXCESS"
	NoStatement Outcome = "NO_STATEMENT"
)

// Decide compares held (bank closing balance) with required (owed to
// customers). Any shortfall is a breach; an excess above tolerance means
// the firm's own money is mixed in.
func Decide(required, held, excessTolerance int64) Outcome {
	switch diff := held - required; {
	case diff < 0:
		return Shortfall
	case diff > excessTolerance:
		return Excess
	default:
		return OK
	}
}
