package safeguarding

import (
	"errors"
	"testing"
	"time"
)

// A trimmed camt.053.001.08 statement: one account, opening and closing
// booked balances, as a bank delivers it.
const camt = `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08">
  <BkToCstmrStmt>
    <GrpHdr><MsgId>STMT-20261130</MsgId><CreDtTm>2026-12-01T05:00:00Z</CreDtTm></GrpHdr>
    <Stmt>
      <Id>1</Id>
      <Acct><Id><IBAN>DE89 3704 0044 0532 0130 00</IBAN></Id><Ccy>EUR</Ccy></Acct>
      <Bal>
        <Tp><CdOrPrtry><Cd>OPBD</Cd></CdOrPrtry></Tp>
        <Amt Ccy="EUR">90000.00</Amt><CdtDbtInd>CRDT</CdtDbtInd>
        <Dt><Dt>2026-11-30</Dt></Dt>
      </Bal>
      <Bal>
        <Tp><CdOrPrtry><Cd>CLBD</Cd></CdOrPrtry></Tp>
        <Amt Ccy="EUR">101234.5</Amt><CdtDbtInd>CRDT</CdtDbtInd>
        <Dt><Dt>2026-11-30</Dt></Dt>
      </Bal>
    </Stmt>
  </BkToCstmrStmt>
</Document>`

func TestParseCamt053_ReadsTheClosingBookedBalance(t *testing.T) {
	got, err := ParseCamt053([]byte(camt))
	if err != nil {
		t.Fatal(err)
	}
	want := Balance{IBAN: "DE89370400440532013000", Currency: "EUR", ValueDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Minor: 10_123_450}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseCamt053_DebitAndDateTimeAndMissing(t *testing.T) {
	debit := `<Document><BkToCstmrStmt><Stmt><Acct><Id><IBAN>X</IBAN></Id></Acct>
	  <Bal><Tp><CdOrPrtry><Cd>CLBD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">5.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><Dt><DtTm>2026-11-30T23:59:59+01:00</DtTm></Dt></Bal>
	</Stmt></BkToCstmrStmt></Document>`
	got, err := ParseCamt053([]byte(debit))
	if err != nil || got[0].Minor != -500 || got[0].ValueDate != time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("debit = %+v, %v", got, err)
	}

	noClosing := `<Document><BkToCstmrStmt><Stmt><Acct><Id><IBAN>X</IBAN></Id></Acct>
	  <Bal><Tp><CdOrPrtry><Cd>OPBD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">1</Amt><CdtDbtInd>CRDT</CdtDbtInd><Dt><Dt>2026-11-30</Dt></Dt></Bal>
	</Stmt></BkToCstmrStmt></Document>`
	if _, err := ParseCamt053([]byte(noClosing)); !errors.Is(err, ErrNoClosingBalance) {
		t.Fatalf("no CLBD: %v", err)
	}
	for _, bad := range []string{"not xml", "<Document/>"} {
		if _, err := ParseCamt053([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestToMinor(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "1": 100, "1.5": 150, "1.05": 105, "123456789.99": 12_345_678_999} {
		if got, err := ToMinor(in, "EUR"); err != nil || got != want {
			t.Errorf("ToMinor(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1.005", "-1", "", "1,00", "abc", ".5"} {
		if _, err := ToMinor(bad, "EUR"); err == nil {
			t.Errorf("ToMinor(%q) accepted", bad)
		}
	}
	if _, err := ToMinor("1", "XYZ"); err == nil {
		t.Error("unknown currency accepted")
	}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		required, held, tol int64
		want                Outcome
	}{
		{100, 100, 0, OK},
		{100, 99, 1000, Shortfall},
		{100, 1100, 1000, OK},
		{100, 1101, 1000, Excess},
		{0, 0, 0, OK},
	}
	for _, c := range cases {
		if got := Decide(c.required, c.held, c.tol); got != c.want {
			t.Errorf("Decide(%d, %d, %d) = %s, want %s", c.required, c.held, c.tol, got, c.want)
		}
	}
}
