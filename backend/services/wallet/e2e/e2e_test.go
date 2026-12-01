//go:build e2e

// Package e2e drives the running docker-compose stack over the Connect
// protocol exactly as the mobile app does: sign up with identity-auth, then
// use the access token against the Wallet and Savings services, which share
// one ledger. Run with:
//
//	docker compose -f backend/docker-compose.yml --profile savings up --build -d
//	cd backend/services/wallet && go test -tags e2e -count=1 ./e2e/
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
	savingsv1 "github.com/borderless/backend/gen/go/savings/v1"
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
	identityService = "borderless.identity.v1.IdentityService"
	savingsService  = "borderless.savings.v1.SavingsService"
	walletService   = "borderless.wallet.v1.WalletService"
)

var identityURL = env("IDENTITY_AUTH_URL", "http://127.0.0.1:8081")
var savingsURL = env("SAVINGS_URL", "http://127.0.0.1:8082")
var walletURL = env("WALLET_URL", "http://127.0.0.1:8083")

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

func TestWalletAndSavingsShareOneLedger(t *testing.T) {
	token, _ := signUp(t)
	auth := map[string]string{"Authorization": "Bearer " + token}

	w := func(method string, req, resp proto.Message) error {
		return call(t, walletURL, walletService, method, req, resp, auth)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	balance := func(currency string) int64 {
		t.Helper()
		var r walletv1.GetBalancesResponse
		must(w("GetBalances", &walletv1.GetBalancesRequest{}, &r))
		for _, b := range r.Balances {
			if b.CurrencyCode == currency {
				return b.MinorUnits
			}
		}
		return 0
	}
	topUp := func(key string, method walletv1.TopUpMethod, minor int64) *walletv1.TopUpResponse {
		t.Helper()
		var r walletv1.TopUpResponse
		must(w("TopUp", &walletv1.TopUpRequest{IdempotencyKey: key, Method: method, Amount: money("EUR", minor)}, &r))
		return &r
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())

	// Refused without a token, and a spoofed user changes nothing.
	for _, h := range []map[string]string{nil, {"Authorization": "Bearer garbage"}, {"x-user-id": "demo-user"}} {
		wantCode(t, call(t, walletURL, walletService, "GetBalances", &walletv1.GetBalancesRequest{}, &walletv1.GetBalancesResponse{}, h), "unauthenticated")
	}

	// A new user holds nothing, and still sees EUR then USD listed at zero.
	var fresh walletv1.GetBalancesResponse
	must(w("GetBalances", &walletv1.GetBalancesRequest{}, &fresh))
	if len(fresh.Balances) != 2 || fresh.Balances[0].CurrencyCode != "EUR" || fresh.Balances[1].CurrencyCode != "USD" {
		t.Fatalf("a new user must see EUR and USD at zero, got %v", fresh.Balances)
	}
	if got := balance("EUR"); got != 0 {
		t.Fatalf("a new user's EUR balance = %d, want 0", got)
	}

	// Savings refuses a deposit the wallet cannot cover (the funds check is on).
	var dep savingsv1.MoveToSavingsResponse
	must(call(t, savingsURL, savingsService, "MoveToSavings", &savingsv1.MoveToSavingsRequest{IdempotencyKey: "poor-" + stamp, Amount: eur(1_000)}, &dep, auth))
	if dep.Status == savingsv1.MoveStatus_MOVE_STATUS_SETTLED || dep.FailureReason != "INSUFFICIENT_FUNDS" {
		t.Fatalf("an empty wallet must not fund Savings: %v", &dep)
	}

	// A bank top-up lands exactly the amount; a card top-up charges a 1%% fee on top.
	if r := topUp("bank-"+stamp, walletv1.TopUpMethod_TOP_UP_METHOD_BANK, 10_000); r.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED || r.Balance.MinorUnits != 10_000 || r.Charged.MinorUnits != 10_000 || !r.Simulated {
		t.Fatalf("bank top-up: %v", r)
	}
	if r := topUp("card-"+stamp, walletv1.TopUpMethod_TOP_UP_METHOD_CARD, 5_000); r.Balance.MinorUnits != 15_000 || r.Charged.MinorUnits != 5_050 {
		t.Fatalf("card top-up (50.00 + 0.50 fee): %v", r)
	}
	// A retry with the same key must not credit twice.
	if r := topUp("bank-"+stamp, walletv1.TopUpMethod_TOP_UP_METHOD_BANK, 10_000); r.Balance.MinorUnits != 15_000 {
		t.Fatalf("retried top-up doubled the balance: %v", r)
	}
	// The same key for another amount is a client bug, not a silent success.
	var bad walletv1.TopUpResponse
	wantCode(t, w("TopUp", &walletv1.TopUpRequest{IdempotencyKey: "bank-" + stamp, Method: walletv1.TopUpMethod_TOP_UP_METHOD_BANK, Amount: money("EUR", 99_999)}, &bad), "failed_precondition")

	// Savings takes its deposit out of the very same wallet, and gives it back.
	var move savingsv1.MoveToSavingsResponse
	must(call(t, savingsURL, savingsService, "MoveToSavings", &savingsv1.MoveToSavingsRequest{IdempotencyKey: "in-" + stamp, Amount: eur(4_000)}, &move, auth))
	if move.Status != savingsv1.MoveStatus_MOVE_STATUS_SETTLED || move.SavingsBalance.MinorUnits != 4_000 {
		t.Fatalf("deposit: %v", &move)
	}
	if got := balance("EUR"); got != 11_000 {
		t.Fatalf("wallet after a 40.00 Savings deposit = %d, want 11000", got)
	}
	var out savingsv1.WithdrawFromSavingsResponse
	must(call(t, savingsURL, savingsService, "WithdrawFromSavings", &savingsv1.WithdrawFromSavingsRequest{IdempotencyKey: "out-" + stamp, Amount: eur(1_000)}, &out, auth))
	if got := balance("EUR"); got != 12_000 {
		t.Fatalf("wallet after taking 10.00 back = %d, want 12000", got)
	}

	// A transfer debit moves money to in-flight, never overdraws, and a refund returns only that.
	debit := func(key string, minor int64) *walletv1.DebitResponse {
		t.Helper()
		var r walletv1.DebitResponse
		must(w("Debit", &walletv1.DebitRequest{IdempotencyKey: key, Amount: money("EUR", minor)}, &r))
		return &r
	}
	if r := debit("d-"+stamp, 2_000); r.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED || r.Balance.MinorUnits != 10_000 {
		t.Fatalf("debit: %v", r)
	}
	if r := debit("d-too-much-"+stamp, 10_001); r.Status == walletv1.MoveStatus_MOVE_STATUS_SETTLED || r.FailureReason != "INSUFFICIENT_FUNDS" {
		t.Fatalf("over-debit: %v", r)
	}
	refund := func(key string, minor int64) *walletv1.RefundResponse {
		t.Helper()
		var r walletv1.RefundResponse
		must(w("Refund", &walletv1.RefundRequest{IdempotencyKey: key, Amount: money("EUR", minor)}, &r))
		return &r
	}
	if r := refund("r-"+stamp, 2_000); r.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED || r.Balance.MinorUnits != 12_000 {
		t.Fatalf("refund: %v", r)
	}
	if r := refund("r-mint-"+stamp, 1); r.Status == walletv1.MoveStatus_MOVE_STATUS_SETTLED {
		t.Fatalf("a refund with nothing in flight must be refused (it would mint money): %v", r)
	}

	// Conversion: the server checks the rate, and a made-up one is refused.
	var conv walletv1.ConvertResponse
	must(w("Convert", &walletv1.ConvertRequest{IdempotencyKey: "c-" + stamp, From: money("EUR", 10_000), To: money("USD", 11_562)}, &conv))
	if conv.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED || conv.FromBalance.MinorUnits != 2_000 || conv.ToBalance.MinorUnits != 11_562 {
		t.Fatalf("convert: %v", &conv)
	}
	var fake walletv1.ConvertResponse
	must(w("Convert", &walletv1.ConvertRequest{IdempotencyKey: "c-fake-" + stamp, From: money("EUR", 1_000), To: money("USD", 99_999)}, &fake))
	if fake.Status == walletv1.MoveStatus_MOVE_STATUS_SETTLED || fake.FailureReason != "RATE_MISMATCH" {
		t.Fatalf("a made-up rate must be refused: %v", &fake)
	}

	// History: newest first, top-ups, refund and conversion, but not the debit.
	var hist walletv1.ListEntriesResponse
	must(w("ListEntries", &walletv1.ListEntriesRequest{}, &hist))
	var kinds []walletv1.EntryKind
	for _, e := range hist.Entries {
		kinds = append(kinds, e.Kind)
	}
	want := []walletv1.EntryKind{walletv1.EntryKind_ENTRY_KIND_CONVERSION, walletv1.EntryKind_ENTRY_KIND_REFUND, walletv1.EntryKind_ENTRY_KIND_TOP_UP, walletv1.EntryKind_ENTRY_KIND_TOP_UP}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("history kinds = %v, want %v", kinds, want)
	}
	if hist.Entries[0].CounterMoney.GetCurrencyCode() != "USD" || hist.Entries[3].Method != walletv1.TopUpMethod_TOP_UP_METHOD_BANK {
		t.Fatalf("history rows lost detail: %v", &hist)
	}
}
