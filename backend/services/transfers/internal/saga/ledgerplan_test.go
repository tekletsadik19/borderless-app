package saga

import "testing"

func testQuote() Quote {
	return Quote{
		ID:           "q1",
		Send:         Money{AmountMinorUnits: 20000, Currency: "EUR"},
		Fee:          Money{AmountMinorUnits: 300, Currency: "EUR"},
		ExchangeRate: 165.0,
		Receive:      Money{AmountMinorUnits: 3250500, Currency: "ETB"},
	}
}

func testAccounts() ledgerAccounts {
	return ledgerAccounts{
		SenderInFlight: "sender", SettlementEUR: "settle", FeeRevenueEUR: "fee",
		FXSuspenseEUR: "fx-eur", FXSuspenseETB: "fx-etb", PayoutETB: "payout",
	}
}

// netByCurrency sums debits minus credits per currency.
func netByCurrency(entries []LedgerEntry) map[string]int64 {
	net := map[string]int64{}
	for _, e := range entries {
		if e.Debit {
			net[e.Amount.Currency] += e.Amount.AmountMinorUnits
		} else {
			net[e.Amount.Currency] -= e.Amount.AmountMinorUnits
		}
	}
	return net
}

func TestPayInEntries_BalancePerCurrency(t *testing.T) {
	for cur, n := range netByCurrency(payInEntries(testAccounts(), "t1", testQuote())) {
		if n != 0 {
			t.Fatalf("pay-in entries net %d in %s, want 0", n, cur)
		}
	}
}

func TestPayoutEntries_BalancePerCurrency(t *testing.T) {
	net := netByCurrency(payoutEntries(testAccounts(), "t1", testQuote()))
	if len(net) != 2 {
		t.Fatalf("payout entries touch %d currencies, want 2 (EUR and ETB)", len(net))
	}
	for cur, n := range net {
		if n != 0 {
			t.Fatalf("payout entries net %d in %s, want 0", n, cur)
		}
	}
}

func TestReversalEntries_OffsetPayInExactly(t *testing.T) {
	a, q := testAccounts(), testQuote()
	combined := append(payInEntries(a, "t1", q), reversalEntries(a, "t1", q)...)

	perAccount := map[string]int64{}
	for _, e := range combined {
		if e.Debit {
			perAccount[e.AccountID] += e.Amount.AmountMinorUnits
		} else {
			perAccount[e.AccountID] -= e.Amount.AmountMinorUnits
		}
	}
	for acct, n := range perAccount {
		if n != 0 {
			t.Fatalf("account %s nets %d after pay-in + reversal, want 0", acct, n)
		}
	}
}

func TestReversalEntries_UseDistinctIdempotencyKeys(t *testing.T) {
	a, q := testAccounts(), testQuote()
	seen := map[string]bool{}
	for _, e := range append(payInEntries(a, "t1", q), reversalEntries(a, "t1", q)...) {
		if seen[e.IdempotencyKey] {
			t.Fatalf("duplicate idempotency key %q — the reversal would be swallowed as a retry of the original", e.IdempotencyKey)
		}
		seen[e.IdempotencyKey] = true
	}
}

func TestPayInEntries_ZeroFee_OmitsFeeLeg(t *testing.T) {
	q := testQuote()
	q.Fee.AmountMinorUnits = 0
	entries := payInEntries(testAccounts(), "t1", q)
	if len(entries) != 2 {
		t.Fatalf("got %d entries with a zero fee, want 2 (the ledger rejects zero-amount entries)", len(entries))
	}
}

func TestPayInEntries_GuardTheSendersInFlightDebit(t *testing.T) {
	e := payInEntries(testAccounts(), "t1", testQuote())[0]
	if e.AccountID != "sender" || !e.Debit || !e.RequireSufficientFunds {
		t.Fatalf("first pay-in entry = %+v, want a guarded debit of the sender's in-flight account", e)
	}
}

func TestReversalEntries_GuardOnlyTheDebits(t *testing.T) {
	for _, e := range reversalEntries(testAccounts(), "t1", testQuote()) {
		if e.Debit != e.RequireSufficientFunds {
			t.Fatalf("reversal entry %+v: every debit must be guarded and no credit needs to be", e)
		}
	}
}
