//go:build e2e

// Package e2e sends money through the running docker-compose stack exactly as
// the mobile app does: sign up, top up the wallet, get and lock a quote, send,
// and watch the balance. It checks that a transfer is funded from the real
// wallet balance, and that a failed one gives the money back. Run with:
//
//	docker compose -f backend/docker-compose.yml --profile savings up --build -d
//	cd backend/services/transfers && go test -tags e2e -count=1 ./e2e/
package e2e

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonv1 "github.com/borderless/backend/gen/go/common/v1"
	identityv1 "github.com/borderless/backend/gen/go/identity/v1"
	kycv1 "github.com/borderless/backend/gen/go/kyc/v1"
	quotesv1 "github.com/borderless/backend/gen/go/quotes/v1"
	recipientsv1 "github.com/borderless/backend/gen/go/recipients/v1"
	transfersv1 "github.com/borderless/backend/gen/go/transfers/v1"
	walletv1 "github.com/borderless/backend/gen/go/wallet/v1"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type connectError struct {
	Status        int
	Code, Message string
}

func (e *connectError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// call POSTs one unary Connect request. headers are extra HTTP headers.
func call(t *testing.T, base, service, method string, req, resp proto.Message, headers map[string]string) error {
	t.Helper()
	body, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	hr, _ := http.NewRequest(http.MethodPost, base+"/"+service+"/"+method, bytes.NewReader(body))
	hr.Header.Set("Content-Type", "application/proto")
	hr.Header.Set("Connect-Protocol-Version", "1")
	for k, v := range headers {
		hr.Header.Set(k, v)
	}
	r, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatalf("is the stack up? %v", err)
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK {
		ce := &connectError{Status: r.StatusCode}
		_ = json.Unmarshal(raw, ce)
		return ce
	}
	if err := proto.Unmarshal(raw, resp); err != nil {
		t.Fatal(err)
	}
	return nil
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if ce, ok := err.(*connectError); !ok || ce.Code != code {
		t.Fatalf("want connect error %q, got %v", code, err)
	}
}

const (
	identityService   = "borderless.identity.v1.IdentityService"
	quotesService     = "borderless.quotes.v1.QuotesService"
	transfersService  = "borderless.transfers.v1.TransfersService"
	walletService     = "borderless.wallet.v1.WalletService"
	recipientsService = "borderless.recipients.v1.RecipientsService"
	kycService        = "borderless.kyc.v1.KycService"
)

var identityURL = env("IDENTITY_AUTH_URL", "http://127.0.0.1:8081")
var quotesURL = env("QUOTES_URL", "http://127.0.0.1:8084")
var transfersURL = env("TRANSFERS_URL", "http://127.0.0.1:8085")
var walletURL = env("WALLET_URL", "http://127.0.0.1:8083")
var recipientsURL = env("RECIPIENTS_URL", "http://127.0.0.1:8086")
var kycURL = env("KYC_URL", "http://127.0.0.1:8089")

var otpLine = regexp.MustCompile(`"identifier":"([^"]+)","code":"(\d+)"`)

// otpFor reads the simulated OTP delivery from identity-auth's log, the
// only place a development OTP exists.
func otpFor(t *testing.T, identifier string) string {
	t.Helper()
	compose := env("COMPOSE_FILE_PATH", "../../../docker-compose.yml")
	for i := 0; i < 20; i++ {
		out, err := exec.Command("docker", "compose", "-f", compose, "logs", "--no-log-prefix", "identity-auth").Output()
		if err != nil {
			t.Fatalf("docker compose logs: %v", err)
		}
		code := ""
		for _, line := range strings.Split(string(out), "\n") {
			if m := otpLine.FindStringSubmatch(line); m != nil && m[1] == identifier {
				code = m[2]
			}
		}
		if code != "" {
			return code
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("no OTP logged for %s", identifier)
	return ""
}

// signUp creates a brand-new user and returns their access token and ID.
func signUp(t *testing.T) (token, userID string) {
	t.Helper()
	phone := fmt.Sprintf("+3198%08d", time.Now().UnixNano()%100000000)
	var otp identityv1.RequestOtpResponse
	if err := call(t, identityURL, identityService, "RequestOtp", &identityv1.RequestOtpRequest{Identifier: phone}, &otp, nil); err != nil {
		t.Fatal(err)
	}
	var v identityv1.VerifyOtpResponse
	if err := call(t, identityURL, identityService, "VerifyOtp", &identityv1.VerifyOtpRequest{OtpRequestId: otp.OtpRequestId, Code: otpFor(t, phone)}, &v, nil); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pk := base64.StdEncoding.EncodeToString(pub)
	// The development attestation: a signature over a fixed statement
	// (see identity-auth's internal/attest SimulatedVerifier).
	sum := sha256.Sum256([]byte("borderless-dev-attestation-v1:IOS_APP_ATTEST:" + pk))
	var set identityv1.SetPinResponse
	if err := call(t, identityURL, identityService, "SetPin", &identityv1.SetPinRequest{
		PreAuthToken: v.PreAuthToken, Pin: "482916", PreferredLanguage: commonv1.Language_LANGUAGE_ENGLISH,
		DeviceAttestation: &identityv1.DeviceAttestation{Platform: "IOS_APP_ATTEST", PublicKey: pk, AttestationObject: ed25519.Sign(priv, sum[:])},
	}, &set, nil); err != nil {
		t.Fatal(err)
	}
	return set.Session.AccessToken, set.Session.UserId
}

func eur(minor int64) *commonv1.Money { return &commonv1.Money{CurrencyCode: "EUR", MinorUnits: minor} }

func money(c string, minor int64) *commonv1.Money {
	return &commonv1.Money{CurrencyCode: c, MinorUnits: minor}
}

type sender struct {
	t     *testing.T
	token string
	auth  map[string]string
}

// newSender signs up and verifies the sender's identity (simulated vendor,
// approved): a transfer to a third country carries the payer's verified
// details (EU TFR), so nobody can send without it.
func newSender(t *testing.T) *sender {
	token, _ := signUp(t)
	s := &sender{t: t, token: token, auth: map[string]string{"Authorization": "Bearer " + token}}
	s.verifyIdentity("Tesfaye")
	return s
}

// verifyIdentity runs the app's KYC steps against the simulated vendor,
// which decides from the last name ("Tesfaye" is approved).
func (s *sender) verifyIdentity(lastName string) {
	s.t.Helper()
	var start kycv1.StartVerificationResponse
	s.must(s.call(kycURL, kycService, "StartVerification", &kycv1.StartVerificationRequest{
		DocumentType: kycv1.DocumentType_DOCUMENT_TYPE_PASSPORT,
		Applicant:    &kycv1.Applicant{FirstName: "Selam", LastName: lastName, BirthYear: 1990, BirthMonth: 4, BirthDay: 2, CountryCode: "NL"},
	}, &start))
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00}
	for _, kind := range []kycv1.PhotoKind{kycv1.PhotoKind_PHOTO_KIND_DOCUMENT_FRONT, kycv1.PhotoKind_PHOTO_KIND_SELFIE} {
		s.must(s.call(kycURL, kycService, "UploadDocument", &kycv1.UploadDocumentRequest{VerificationId: start.VerificationId, Photo: kind, Jpeg: jpeg}, &kycv1.UploadDocumentResponse{}))
	}
	var done kycv1.SubmitVerificationResponse
	s.must(s.call(kycURL, kycService, "SubmitVerification", &kycv1.SubmitVerificationRequest{VerificationId: start.VerificationId}, &done))
	if done.Status.GetState() != kycv1.VerificationState_VERIFICATION_STATE_VERIFIED {
		s.t.Fatalf("identity not verified: %v", &done)
	}
}

func (s *sender) call(base, service, method string, req, resp proto.Message) error {
	return call(s.t, base, service, method, req, resp, s.auth)
}

func (s *sender) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *sender) balance(currency string) int64 {
	s.t.Helper()
	var r walletv1.GetBalancesResponse
	s.must(s.call(walletURL, walletService, "GetBalances", &walletv1.GetBalancesRequest{}, &r))
	for _, b := range r.Balances {
		if b.CurrencyCode == currency {
			return b.MinorUnits
		}
	}
	return 0
}

func (s *sender) topUp(minor int64) {
	s.t.Helper()
	var r walletv1.TopUpResponse
	s.must(s.call(walletURL, walletService, "TopUp", &walletv1.TopUpRequest{IdempotencyKey: fmt.Sprintf("top-%d", time.Now().UnixNano()), Method: walletv1.TopUpMethod_TOP_UP_METHOD_BANK, Amount: eur(minor)}, &r))
	if r.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED {
		s.t.Fatalf("top-up not settled: %v", &r)
	}
}

// lockedQuote gets and locks a quote for send minor units of EUR.
func (s *sender) lockedQuote(send int64) *quotesv1.GetQuoteResponse {
	s.t.Helper()
	var q quotesv1.GetQuoteResponse
	s.must(s.call(quotesURL, quotesService, "GetQuote", &quotesv1.GetQuoteRequest{SendAmount: eur(send)}, &q))
	s.must(s.call(quotesURL, quotesService, "LockRate", &quotesv1.LockRateRequest{QuoteId: q.QuoteId}, &quotesv1.LockRateResponse{}))
	return &q
}

// saved saves a recipient the way the app does — check the partner's name,
// then confirm it — and returns the saved recipient's ID.
func (s *sender) saved(rail recipientsv1.PayoutRail, account string) string {
	s.t.Helper()
	var chk recipientsv1.CheckRecipientNameResponse
	s.must(s.call(recipientsURL, recipientsService, "CheckRecipientName", &recipientsv1.CheckRecipientNameRequest{Rail: rail, AccountReference: account}, &chk))
	if !chk.Found {
		s.t.Fatalf("simulated partner has no account %s", account)
	}
	var add recipientsv1.AddRecipientResponse
	s.must(s.call(recipientsURL, recipientsService, "AddRecipient", &recipientsv1.AddRecipientRequest{
		Rail: rail, AccountReference: account, DisplayName: "Mom", ConfirmedResolvedName: chk.ResolvedName,
	}, &add))
	return add.RecipientId
}

func (s *sender) mom() string {
	return s.saved(recipientsv1.PayoutRail_PAYOUT_RAIL_TELEBIRR, "+251911000000")
}

func (s *sender) send(key, quoteID, to string) (*transfersv1.Transfer, error) {
	var r transfersv1.CreateTransferResponse
	err := s.call(transfersURL, transfersService, "CreateTransfer", &transfersv1.CreateTransferRequest{IdempotencyKey: key, QuoteId: quoteID, RecipientId: to}, &r)
	return r.Transfer, err
}

// settled polls until the transfer reaches a terminal status.
func (s *sender) settled(id string) *transfersv1.Transfer {
	s.t.Helper()
	for i := 0; i < 60; i++ {
		var r transfersv1.GetTransferResponse
		s.must(s.call(transfersURL, transfersService, "GetTransfer", &transfersv1.GetTransferRequest{TransferId: id}, &r))
		switch r.Transfer.Status {
		case transfersv1.Status_STATUS_COMPLETED, transfersv1.Status_STATUS_FAILED:
			return r.Transfer
		}
		time.Sleep(500 * time.Millisecond)
	}
	s.t.Fatalf("transfer %s never finished", id)
	return nil
}

func key(prefix string) string { return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano()) }

func TestSendingMoneyIsPaidFromTheWalletBalance(t *testing.T) {
	s := newSender(t)
	s.topUp(10_000)
	q := s.lockedQuote(4_000)

	k := key("happy")
	recipient := s.mom()
	tr, err := s.send(k, q.QuoteId, recipient)
	s.must(err)
	done := s.settled(tr.TransferId)
	if done.Status != transfersv1.Status_STATUS_COMPLETED {
		t.Fatalf("transfer ended %v: %s / %s", done.Status, done.PlainLanguageStatus, done.PlainLanguageDetail)
	}
	if got := s.balance("EUR"); got != 10_000-4_000 {
		t.Fatalf("balance after sending €40.00 = %d, want %d: the wallet must pay for the transfer", got, 6_000)
	}
	if done.SendAmount.GetMinorUnits() != 4_000 || done.ReceiveAmount.GetCurrencyCode() != "ETB" || done.RecipientId != recipient {
		t.Fatalf("transfer does not describe itself: %v", done)
	}

	// A retry of the same request is the same transfer and takes nothing more.
	again, err := s.send(k, q.QuoteId, recipient)
	s.must(err)
	if again.TransferId != tr.TransferId {
		t.Fatalf("a retry started a second transfer: %s vs %s", again.TransferId, tr.TransferId)
	}
	if got := s.balance("EUR"); got != 6_000 {
		t.Fatalf("a retry moved money again: balance %d, want 6000", got)
	}

	// The transfer shows in the sender's list.
	var list transfersv1.ListTransfersResponse
	s.must(s.call(transfersURL, transfersService, "ListTransfers", &transfersv1.ListTransfersRequest{}, &list))
	found := false
	for _, x := range list.Transfers {
		found = found || x.TransferId == tr.TransferId
	}
	if !found {
		t.Fatalf("ListTransfers = %v, want it to include %s", &list, tr.TransferId)
	}
}

func TestATransferTheBalanceCannotCoverMovesNothing(t *testing.T) {
	s := newSender(t)
	s.topUp(1_000)
	q := s.lockedQuote(5_000)

	tr, err := s.send(key("poor"), q.QuoteId, s.mom())
	s.must(err)
	done := s.settled(tr.TransferId)
	if done.Status != transfersv1.Status_STATUS_FAILED || done.PlainLanguageStatus != "Not enough in your balance" {
		t.Fatalf("transfer = %v / %s, want a failure that says the balance is short", done.Status, done.PlainLanguageStatus)
	}
	if got := s.balance("EUR"); got != 1_000 {
		t.Fatalf("a refused transfer changed the balance to %d, want 1000", got)
	}
}

func TestAFailedPayoutGivesTheMoneyBack(t *testing.T) {
	s := newSender(t)
	s.topUp(10_000)
	q := s.lockedQuote(3_000)

	// Take one payout rail down for a few minutes, only for this test.
	const partner = "mpesa"
	sql := fmt.Sprintf(`INSERT INTO scenario_overrides (id, capability, partner_id, target_ref, scenario, expires_at) VALUES (gen_random_uuid(), 'PAYOUT', '%s', '*', 'DOWN', now() + interval '3 minutes')`, partner)
	psql(t, sql)
	t.Cleanup(func() { psql(t, fmt.Sprintf(`DELETE FROM scenario_overrides WHERE partner_id = '%s'`, partner)) })

	tr, err := s.send(key("down"), q.QuoteId, s.saved(recipientsv1.PayoutRail_PAYOUT_RAIL_MPESA, "0700000001"))
	s.must(err)
	done := s.settled(tr.TransferId)
	if done.Status != transfersv1.Status_STATUS_FAILED || done.PlainLanguageDetail != "Your money is back in your balance." {
		t.Fatalf("transfer = %v / %q, want a failure that says the money is back", done.Status, done.PlainLanguageDetail)
	}
	if got := s.balance("EUR"); got != 10_000 {
		t.Fatalf("balance after a failed payout = %d, want the full 10000 back", got)
	}
}

func TestATransferBelongsToItsSender(t *testing.T) {
	alice, bob := newSender(t), newSender(t)
	alice.topUp(5_000)
	q := alice.lockedQuote(1_000)
	shared := key("mine")
	recipient := alice.mom()
	tr, err := alice.send(shared, q.QuoteId, recipient)
	alice.must(err)

	var r transfersv1.GetTransferResponse
	wantCode(t, bob.call(transfersURL, transfersService, "GetTransfer", &transfersv1.GetTransferRequest{TransferId: tr.TransferId}, &r), "not_found")
	wantCode(t, call(t, transfersURL, transfersService, "GetTransfer", &transfersv1.GetTransferRequest{TransferId: tr.TransferId}, &r, nil), "unauthenticated")
	wantCode(t, call(t, transfersURL, transfersService, "CreateTransfer", &transfersv1.CreateTransferRequest{IdempotencyKey: "k", QuoteId: "q", RecipientId: recipient}, &transfersv1.CreateTransferResponse{}, nil), "unauthenticated")

	// The same key from someone else is a different transfer, not Alice's.
	bq := bob.lockedQuote(1_000)
	// Bob cannot pay Alice's saved recipient: the server resolves it as Bob.
	_, err = bob.send(key("theirs"), bq.QuoteId, recipient)
	wantCode(t, err, "failed_precondition")
	other, err := bob.send(shared, bq.QuoteId, bob.mom())
	bob.must(err)
	if other.TransferId == tr.TransferId {
		t.Fatal("two users reusing a key got the same transfer")
	}
}

// psql runs one statement against the partner-adapters database in the stack.
func psql(t *testing.T, statement string) {
	t.Helper()
	compose := env("COMPOSE_FILE_PATH", "../../../docker-compose.yml")
	out, err := exec.Command("docker", "compose", "-f", compose, "exec", "-T", "postgres", "psql", "-U", "borderless", "-d", "partner_adapters", "-c", statement).CombinedOutput()
	if err != nil {
		t.Fatalf("psql: %v\n%s", err, out)
	}
}

func (s *sender) cancel(id string) *transfersv1.CancelTransferResponse {
	s.t.Helper()
	var r transfersv1.CancelTransferResponse
	s.must(s.call(transfersURL, transfersService, "CancelTransfer", &transfersv1.CancelTransferRequest{TransferId: id}, &r))
	return &r
}

func (s *sender) status(id string) transfersv1.Status {
	s.t.Helper()
	var r transfersv1.GetTransferResponse
	s.must(s.call(transfersURL, transfersService, "GetTransfer", &transfersv1.GetTransferRequest{TransferId: id}, &r))
	return r.Transfer.Status
}

// A transfer above €1,000 waits for a compliance review, which leaves a
// window to change your mind in.
func TestCancellingATransferThatIsBeingReviewedTakesNothing(t *testing.T) {
	s := newSender(t)
	s.topUp(120_000)
	q := s.lockedQuote(100_100)

	tr, err := s.send(key("review"), q.QuoteId, s.mom())
	s.must(err)
	for i := 0; i < 40 && s.status(tr.TransferId) != transfersv1.Status_STATUS_COMPLIANCE_REVIEW; i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if got := s.status(tr.TransferId); got != transfersv1.Status_STATUS_COMPLIANCE_REVIEW {
		t.Fatalf("a €1,001 transfer should wait for review, is %v", got)
	}

	if r := s.cancel(tr.TransferId); !r.Cancelled {
		t.Fatalf("cancel refused: %v", r)
	}
	if got := s.status(tr.TransferId); got != transfersv1.Status_STATUS_CANCELLED {
		t.Fatalf("after cancelling the transfer is %v, want CANCELLED", got)
	}
	if got := s.balance("EUR"); got != 120_000 {
		t.Fatalf("balance = %d after cancelling a transfer that took nothing, want 120000", got)
	}
	// A repeated tap is harmless.
	if r := s.cancel(tr.TransferId); !r.Cancelled {
		t.Fatalf("a repeated cancel = %v, want it accepted", r)
	}
}

func TestACompletedTransferCannotBeCancelledOrRefunded(t *testing.T) {
	s := newSender(t)
	s.topUp(10_000)
	q := s.lockedQuote(2_000)
	tr, err := s.send(key("done"), q.QuoteId, s.mom())
	s.must(err)
	if done := s.settled(tr.TransferId); done.Status != transfersv1.Status_STATUS_COMPLETED {
		t.Fatalf("transfer ended %v", done.Status)
	}

	if r := s.cancel(tr.TransferId); r.Cancelled || r.Reason != "FINISHED" {
		t.Fatalf("cancel of a completed transfer = %v, want refused as FINISHED", r)
	}
	wantCode(t, s.call(transfersURL, transfersService, "RequestRefund", &transfersv1.RequestRefundRequest{TransferId: tr.TransferId}, &transfersv1.RequestRefundResponse{}), "failed_precondition")
	if got := s.balance("EUR"); got != 8_000 {
		t.Fatalf("balance = %d, want 8000: a refused cancel must not move money", got)
	}
}

func TestSomeoneElsesTransferCannotBeCancelled(t *testing.T) {
	alice, bob := newSender(t), newSender(t)
	alice.topUp(120_000)
	tr, err := alice.send(key("hers"), alice.lockedQuote(100_100).QuoteId, alice.mom())
	alice.must(err)
	t.Cleanup(func() { alice.cancel(tr.TransferId) }) // don't leave a held transfer waiting in the dev stack
	wantCode(t, bob.call(transfersURL, transfersService, "CancelTransfer", &transfersv1.CancelTransferRequest{TransferId: tr.TransferId}, &transfersv1.CancelTransferResponse{}), "not_found")
}
