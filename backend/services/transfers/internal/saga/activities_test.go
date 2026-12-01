package saga

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"go.temporal.io/sdk/temporal"
)

type fakeLedger struct {
	accounts map[string]string // "ownerType|ownerID|currency|type" -> id
	posted   map[string][]LedgerEntry
	postErr  error
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{accounts: map[string]string{}, posted: map[string][]LedgerEntry{}}
}

func (f *fakeLedger) EnsureAccount(_ context.Context, ownerType, ownerID, currency, accountType string) (string, error) {
	k := ownerType + "|" + ownerID + "|" + currency + "|" + accountType
	if id, ok := f.accounts[k]; ok {
		return id, nil
	}
	id := "acct" + strconv.Itoa(len(f.accounts))
	f.accounts[k] = id
	return id, nil
}

func (f *fakeLedger) PostEntries(_ context.Context, transactionID string, entries []LedgerEntry) error {
	if f.postErr != nil {
		return f.postErr
	}
	f.posted[transactionID] = entries
	return nil
}

type fakeWallet struct {
	hold, release WalletResult
	err           error
	held, freed   []Money
	keys          []string
}

func (f *fakeWallet) Hold(_ context.Context, _, key string, amt Money) (WalletResult, error) {
	f.held, f.keys = append(f.held, amt), append(f.keys, key)
	return f.hold, f.err
}

func (f *fakeWallet) Release(_ context.Context, _, key string, amt Money) (WalletResult, error) {
	f.freed, f.keys = append(f.freed, amt), append(f.keys, key)
	return f.release, f.err
}

type fakePartners struct {
	payout        PartnerResult
	err           error
	gotPayoutRef  string
	gotPayoutPart string
	gotAmount     Money
}

func (f *fakePartners) InitiatePayout(_ context.Context, _, _, partnerID, ref string, amt Money) (PartnerResult, error) {
	f.gotPayoutPart, f.gotPayoutRef, f.gotAmount = partnerID, ref, amt
	return f.payout, f.err
}

type fakeQuotes struct {
	q   Quote
	err error
}

func (f *fakeQuotes) GetLockedQuote(context.Context, string) (Quote, error) { return f.q, f.err }

func isNonRetryable(err error) bool {
	var appErr *temporal.ApplicationError
	return errors.As(err, &appErr) && appErr.NonRetryable()
}

func TestReserveQuote_ClientError_IsNonRetryable(t *testing.T) {
	a := &Activities{Quotes: &fakeQuotes{err: errors.New("expired")}}
	if _, err := a.ReserveQuote(context.Background(), testInput); !isNonRetryable(err) {
		t.Fatalf("ReserveQuote() error = %v, want a non-retryable application error", err)
	}
}

func TestHoldFunds_TakesTheQuotedSendAmountUnderAStableKey(t *testing.T) {
	w := &fakeWallet{hold: WalletResult{Settled: true}}
	a := &Activities{Wallet: w}
	for i := 0; i < 2; i++ { // a retry
		if err := a.HoldFunds(context.Background(), testInput, testQuote()); err != nil {
			t.Fatalf("HoldFunds() error = %v", err)
		}
	}
	if w.held[0] != testQuote().Send {
		t.Fatalf("held %+v, want the quote's send amount %+v", w.held[0], testQuote().Send)
	}
	if w.keys[0] != w.keys[1] || w.keys[0] != "t1:fund:hold" {
		t.Fatalf("keys = %v, want the same stable key on every attempt", w.keys)
	}
}

func TestHoldFunds_NotEnoughMoney_IsNonRetryableAndTyped(t *testing.T) {
	a := &Activities{Wallet: &fakeWallet{hold: WalletResult{Reason: "INSUFFICIENT_FUNDS"}}}
	err := a.HoldFunds(context.Background(), testInput, testQuote())
	if !isNonRetryable(err) || !isType(err, errTypeFunds) {
		t.Fatalf("HoldFunds() error = %v, want a non-retryable InsufficientFunds error", err)
	}
}

func TestHoldFunds_OtherRefusal_IsNonRetryable(t *testing.T) {
	a := &Activities{Wallet: &fakeWallet{hold: WalletResult{Reason: "ACCOUNT_FROZEN"}}}
	if err := a.HoldFunds(context.Background(), testInput, testQuote()); !isNonRetryable(err) || isType(err, errTypeFunds) {
		t.Fatalf("HoldFunds() error = %v, want a non-retryable error that is not InsufficientFunds", err)
	}
}

func TestHoldFunds_TransportError_IsRetryable(t *testing.T) {
	a := &Activities{Wallet: &fakeWallet{err: errors.New("connection reset")}}
	err := a.HoldFunds(context.Background(), testInput, testQuote())
	if err == nil || isNonRetryable(err) {
		t.Fatalf("HoldFunds() error = %v, want a retryable error (the key makes a retry safe)", err)
	}
}

func TestReleaseFunds_ReturnsTheSameAmountUnderItsOwnKey(t *testing.T) {
	w := &fakeWallet{release: WalletResult{Settled: true}}
	a := &Activities{Wallet: w}
	if err := a.ReleaseFunds(context.Background(), testInput, testQuote()); err != nil {
		t.Fatalf("ReleaseFunds() error = %v", err)
	}
	if w.freed[0] != testQuote().Send || w.keys[0] != "t1:fund:release" {
		t.Fatalf("released %+v under %q, want the quote's send amount under the release key", w.freed, w.keys)
	}
}

func TestPostLedger_ARefusedPostingIsNotRetried(t *testing.T) {
	l := newFakeLedger()
	l.postErr = ErrLedgerRefused
	a := &Activities{Ledger: l}
	if err := a.PostLedgerEntryPayIn(context.Background(), testInput, testQuote()); !isNonRetryable(err) {
		t.Fatalf("PostLedgerEntryPayIn() error = %v, want non-retryable when the ledger refuses on its rules", err)
	}
}

func TestInitiatePayout_SendsReceiveAmountToParsedPartner(t *testing.T) {
	p := &fakePartners{payout: PartnerResult{Succeeded: true}}
	a := &Activities{Partners: p}

	if _, err := a.InitiatePayout(context.Background(), testInput, testQuote()); err != nil {
		t.Fatalf("InitiatePayout() error = %v", err)
	}
	if p.gotPayoutPart != "telebirr" || p.gotPayoutRef != "+251911000000" {
		t.Fatalf("payout went to %s/%s, want telebirr/+251911000000", p.gotPayoutPart, p.gotPayoutRef)
	}
	if p.gotAmount != testQuote().Receive {
		t.Fatalf("payout amount = %+v, want the quote's ETB receive amount %+v", p.gotAmount, testQuote().Receive)
	}
}

func TestInitiatePayout_MalformedRecipient_IsNonRetryable(t *testing.T) {
	in := testInput
	in.RecipientID = "no-colon"
	a := &Activities{Partners: &fakePartners{}}
	if _, err := a.InitiatePayout(context.Background(), in, testQuote()); !isNonRetryable(err) {
		t.Fatalf("InitiatePayout() error = %v, want a non-retryable error for a malformed recipient", err)
	}
}

func TestPostLedgerEntries_UseSameAccountsAcrossPhases(t *testing.T) {
	l := newFakeLedger()
	a := &Activities{Ledger: l}
	ctx := context.Background()

	if err := a.PostLedgerEntryPayIn(ctx, testInput, testQuote()); err != nil {
		t.Fatalf("PostLedgerEntryPayIn() error = %v", err)
	}
	if err := a.PostLedgerEntryPayout(ctx, testInput, testQuote()); err != nil {
		t.Fatalf("PostLedgerEntryPayout() error = %v", err)
	}

	if len(l.posted) != 2 {
		t.Fatalf("posted %d transactions, want 2 (pay-in and payout)", len(l.posted))
	}
	// The settlement account credited by the pay-in must be the one the
	// payout debits, or the books wouldn't chain.
	payIn := l.posted[txID(testInput.TransferID, "payin")]
	payout := l.posted[txID(testInput.TransferID, "payout")]
	creditedBySettlement := payIn[1].AccountID // [0] is the sender's in-flight debit
	if payout[0].AccountID != creditedBySettlement || !payout[0].Debit {
		t.Fatalf("payout debits %s, want the settlement account %s the pay-in credited", payout[0].AccountID, creditedBySettlement)
	}
}

func TestPostLedgerEntry_Retry_ReusesIdenticalTransactionAndKeys(t *testing.T) {
	l := newFakeLedger()
	a := &Activities{Ledger: l}
	ctx := context.Background()

	_ = a.PostLedgerEntryPayIn(ctx, testInput, testQuote())
	first := append([]LedgerEntry(nil), l.posted[txID(testInput.TransferID, "payin")]...)
	_ = a.PostLedgerEntryPayIn(ctx, testInput, testQuote())
	second := l.posted[txID(testInput.TransferID, "payin")]

	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("entry %d differs across retries: %+v vs %+v — the ledger could not dedupe them", i, first[i], second[i])
		}
	}
}

func TestParseRecipient(t *testing.T) {
	for _, bad := range []string{"", "telebirr", ":ref", "telebirr:"} {
		if _, _, err := parseRecipient(bad); err == nil {
			t.Errorf("parseRecipient(%q) error = nil, want an error", bad)
		}
	}
	p, r, err := parseRecipient("mpesa:+254700000000")
	if err != nil || p != "mpesa" || r != "+254700000000" {
		t.Fatalf("parseRecipient() = (%q, %q, %v)", p, r, err)
	}
}
