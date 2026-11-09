package saga

import "github.com/google/uuid"

// ledgerNamespace makes account-owner and transaction UUIDs
// deterministic: the same user, internal account name, or
// transfer+phase always maps to the same UUID, which is what lets a
// retried activity re-derive identical ledger keys and hit the ledger's
// idempotency guarantee instead of double-posting.
var ledgerNamespace = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8") // uuid.NameSpaceURL

func deterministicUUID(name string) string {
	return uuid.NewSHA1(ledgerNamespace, []byte("borderless:"+name)).String()
}

// ledgerAccounts are the resolved ledger account IDs one transfer
// posts against.
type ledgerAccounts struct {
	SenderInFlight string // the sender's in-flight account: where the wallet hold sits until it is settled
	SettlementEUR  string // internal: EUR held for conversion
	FeeRevenueEUR  string // internal: our fee
	FXSuspenseEUR  string // internal: EUR side of the conversion
	FXSuspenseETB  string // internal: ETB side of the conversion
	PayoutETB      string // partner: ETB owed to the payout partner
}

func txID(transferID, phase string) string {
	return deterministicUUID("tx:" + transferID + ":" + phase)
}

func key(transferID, phase, leg string) string { return transferID + ":" + phase + ":" + leg }

// payInEntries settles the wallet hold: the sender's in-flight EUR (debit)
// is split between the EUR held for conversion (net of fee) and our fee
// revenue. The guard means a hold that was never taken can't be settled.
// Balanced in EUR by construction: send = net + fee.
func payInEntries(a ledgerAccounts, transferID string, q Quote) []LedgerEntry {
	net := Money{AmountMinorUnits: q.Send.AmountMinorUnits - q.Fee.AmountMinorUnits, Currency: q.Send.Currency}
	entries := []LedgerEntry{
		{AccountID: a.SenderInFlight, Amount: q.Send, Debit: true, RequireSufficientFunds: true, IdempotencyKey: key(transferID, "payin", "sender-debit")},
		{AccountID: a.SettlementEUR, Amount: net, Debit: false, IdempotencyKey: key(transferID, "payin", "settlement-credit")},
	}
	if q.Fee.AmountMinorUnits > 0 {
		entries = append(entries, LedgerEntry{AccountID: a.FeeRevenueEUR, Amount: q.Fee, Debit: false, IdempotencyKey: key(transferID, "payin", "fee-credit")})
	}
	return entries
}

// payoutEntries books the conversion and payout. Each currency is
// balanced on its own: EUR leaves settlement into the FX suspense
// account, ETB leaves the ETB suspense account to the payout partner.
func payoutEntries(a ledgerAccounts, transferID string, q Quote) []LedgerEntry {
	net := Money{AmountMinorUnits: q.Send.AmountMinorUnits - q.Fee.AmountMinorUnits, Currency: q.Send.Currency}
	return []LedgerEntry{
		{AccountID: a.SettlementEUR, Amount: net, Debit: true, IdempotencyKey: key(transferID, "payout", "settlement-debit")},
		{AccountID: a.FXSuspenseEUR, Amount: net, Debit: false, IdempotencyKey: key(transferID, "payout", "fx-eur-credit")},
		{AccountID: a.FXSuspenseETB, Amount: q.Receive, Debit: true, IdempotencyKey: key(transferID, "payout", "fx-etb-debit")},
		{AccountID: a.PayoutETB, Amount: q.Receive, Debit: false, IdempotencyKey: key(transferID, "payout", "partner-credit")},
	}
}

// reversalEntries is the exact inverse of payInEntries: it puts the money
// back in the sender's in-flight account, from where Release returns it. — the ledger is
// append-only, so undoing a pay-in means posting offsetting entries,
// never editing or deleting the originals.
func reversalEntries(a ledgerAccounts, transferID string, q Quote) []LedgerEntry {
	orig := payInEntries(a, transferID, q)
	out := make([]LedgerEntry, 0, len(orig))
	for _, e := range orig {
		out = append(out, LedgerEntry{
			AccountID: e.AccountID,
			Amount:    e.Amount,
			Debit:     !e.Debit,
			// Reversing the settlement account must not overdraw it; the
			// sender's side is a credit, which needs no guard.
			RequireSufficientFunds: !e.Debit,
			IdempotencyKey:         key(transferID, "reversal", e.IdempotencyKey[len(transferID)+len(":payin:"):]),
		})
	}
	return out
}
