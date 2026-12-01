//go:build e2e

// Package e2e drives the running docker-compose Savings stack (with the Wallet service that funds it) over the
// Connect protocol exactly as the mobile app does: sign up with
// identity-auth, then use the access token against Savings. Run with:
//
//	docker compose -f backend/docker-compose.yml --profile savings up --build -d
//	cd backend/services/savings && go test -tags e2e -count=1 ./e2e/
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

func TestSavingsOverTheMobileFront(t *testing.T) {
	token, _ := signUp(t)
	auth := map[string]string{"Authorization": "Bearer " + token}

	// No token, a bad token, and a spoofed user with no token are all refused.
	get := func(h map[string]string) error {
		return call(t, savingsURL, savingsService, "GetSavings", &savingsv1.GetSavingsRequest{CurrencyCode: "EUR"}, &savingsv1.GetSavingsResponse{}, h)
	}
	wantCode(t, get(nil), "unauthenticated")
	wantCode(t, get(map[string]string{"Authorization": "Bearer garbage"}), "unauthenticated")
	wantCode(t, get(map[string]string{"x-user-id": "demo-user"}), "unauthenticated")

	// A fresh user starts at zero.
	var o savingsv1.GetSavingsResponse
	if err := call(t, savingsURL, savingsService, "GetSavings", &savingsv1.GetSavingsRequest{CurrencyCode: "EUR"}, &o, auth); err != nil {
		t.Fatal(err)
	}
	if o.Balance.GetMinorUnits() != 0 {
		t.Fatalf("new user should have nothing saved: %v", &o)
	}

	move := func(key string, amount int64) *savingsv1.MoveToSavingsResponse {
		var r savingsv1.MoveToSavingsResponse
		if err := call(t, savingsURL, savingsService, "MoveToSavings", &savingsv1.MoveToSavingsRequest{IdempotencyKey: key, Amount: eur(amount)}, &r, auth); err != nil {
			t.Fatal(err)
		}
		return &r
	}
	withdraw := func(key string, amount int64) *savingsv1.WithdrawFromSavingsResponse {
		var r savingsv1.WithdrawFromSavingsResponse
		if err := call(t, savingsURL, savingsService, "WithdrawFromSavings", &savingsv1.WithdrawFromSavingsRequest{IdempotencyKey: key, Amount: eur(amount)}, &r, auth); err != nil {
			t.Fatal(err)
		}
		return &r
	}

	// Savings takes its money from the user's wallet, so fund it first, as a
	// real user would: a bank top-up through the wallet service.
	key := fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	var top walletv1.TopUpResponse
	if err := call(t, walletURL, "borderless.wallet.v1.WalletService", "TopUp", &walletv1.TopUpRequest{
		IdempotencyKey: key + "-fund", Method: walletv1.TopUpMethod_TOP_UP_METHOD_BANK, Amount: eur(10_000),
	}, &top, auth); err != nil || top.Status != walletv1.MoveStatus_MOVE_STATUS_SETTLED {
		t.Fatalf("funding the wallet: %v, %v", &top, err)
	}
	if r := move(key, 10_000); r.Status != savingsv1.MoveStatus_MOVE_STATUS_SETTLED || r.SavingsBalance.MinorUnits != 10_000 {
		t.Fatalf("deposit: %v", r)
	}
	// A retry with the same key must not move money twice.
	if r := move(key, 10_000); r.SavingsBalance.MinorUnits != 10_000 {
		t.Fatalf("retry double-moved: %v", r)
	}
	if r := withdraw(key+"-w", 4_000); r.Status != savingsv1.MoveStatus_MOVE_STATUS_SETTLED || r.SavingsBalance.MinorUnits != 6_000 {
		t.Fatalf("withdraw: %v", r)
	}
	// Taking out more than is saved fails and changes nothing.
	if r := withdraw(key+"-too-much", 6_001); r.Status == savingsv1.MoveStatus_MOVE_STATUS_SETTLED || r.FailureReason != "INSUFFICIENT_FUNDS" || r.SavingsBalance.MinorUnits != 6_000 {
		t.Fatalf("over-withdraw: %v", r)
	}

	// Claiming to be another user changes nothing: the token decides.
	spoof := map[string]string{"Authorization": "Bearer " + token, "x-user-id": "demo-user"}
	var again savingsv1.GetSavingsResponse
	if err := call(t, savingsURL, savingsService, "GetSavings", &savingsv1.GetSavingsRequest{CurrencyCode: "EUR"}, &again, spoof); err != nil {
		t.Fatal(err)
	}
	if again.Balance.GetMinorUnits() != 6_000 {
		t.Fatalf("x-user-id must be ignored; saw %v", &again)
	}
}
