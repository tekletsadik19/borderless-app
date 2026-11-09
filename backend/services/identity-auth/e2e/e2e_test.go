//go:build e2e

// Package e2e drives the running docker-compose stack over the Connect
// protocol exactly as the mobile app does. Run with:
//
//	docker compose -f backend/docker-compose.yml up --build -d
//	cd backend/services/identity-auth && go test -tags e2e -count=1 ./e2e/
package e2e

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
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
	"github.com/borderless/backend/services/identity-auth/internal/attest"
)

func baseURL() string {
	if v := os.Getenv("IDENTITY_AUTH_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:8081"
}

type connectError struct {
	Status        int
	Code, Message string
}

func (e *connectError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

func call(t *testing.T, method string, req, resp proto.Message, bearer string) error {
	t.Helper()
	body, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	hr, _ := http.NewRequest(http.MethodPost, baseURL()+"/borderless.identity.v1.IdentityService/"+method, bytes.NewReader(body))
	hr.Header.Set("Content-Type", "application/proto")
	hr.Header.Set("Connect-Protocol-Version", "1")
	if bearer != "" {
		hr.Header.Set("Authorization", "Bearer "+bearer)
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

func mustCall(t *testing.T, method string, req, resp proto.Message, bearer string) {
	t.Helper()
	if err := call(t, method, req, resp, bearer); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	ce, ok := err.(*connectError)
	if !ok || ce.Code != code {
		t.Fatalf("want connect error %q, got %v", code, err)
	}
}

var otpLine = regexp.MustCompile(`"identifier":"([^"]+)","code":"(\d+)"`)

// otpFor reads the simulated delivery from the service log, the only place
// a development OTP exists.
func otpFor(t *testing.T, identifier string) string {
	t.Helper()
	compose := os.Getenv("COMPOSE_FILE_PATH")
	if compose == "" {
		compose = "../../../docker-compose.yml"
	}
	var code string
	for i := 0; i < 20 && code == ""; i++ {
		out, err := exec.Command("docker", "compose", "-f", compose, "logs", "--no-log-prefix", "identity-auth").Output()
		if err != nil {
			t.Fatalf("docker compose logs: %v", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if m := otpLine.FindStringSubmatch(line); m != nil && m[1] == identifier {
				code = m[2]
			}
		}
		if code == "" {
			time.Sleep(250 * time.Millisecond)
		}
	}
	if code == "" {
		t.Fatalf("no OTP logged for %s", identifier)
	}
	return code
}

type device struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

func newDevice(t *testing.T) device {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return device{pub, priv}
}

func (d device) attestation() *identityv1.DeviceAttestation {
	pk := base64.StdEncoding.EncodeToString(d.pub)
	return &identityv1.DeviceAttestation{
		Platform:          attest.PlatformIOS,
		PublicKey:         pk,
		AttestationObject: ed25519.Sign(d.priv, attest.AttestedStatement(attest.PlatformIOS, pk)),
	}
}

func verifyPhone(t *testing.T, phone string) *identityv1.VerifyOtpResponse {
	t.Helper()
	time.Sleep(1100 * time.Millisecond) // the stack runs with a 1s resend cooldown
	var otp identityv1.RequestOtpResponse
	mustCall(t, "RequestOtp", &identityv1.RequestOtpRequest{Identifier: phone}, &otp, "")
	var v identityv1.VerifyOtpResponse
	mustCall(t, "VerifyOtp", &identityv1.VerifyOtpRequest{OtpRequestId: otp.OtpRequestId, Code: otpFor(t, phone)}, &v, "")
	return &v
}

func TestFullAuthLifecycle(t *testing.T) {
	phone := fmt.Sprintf("+3197%08d", time.Now().UnixNano()%100000000)
	const pin = "482916"
	dev := newDevice(t)

	// A wrong code is refused and does not reveal why.
	var otp identityv1.RequestOtpResponse
	mustCall(t, "RequestOtp", &identityv1.RequestOtpRequest{Identifier: phone}, &otp, "")
	// Asking again straight away hits the resend cooldown.
	wantCode(t, call(t, "RequestOtp", &identityv1.RequestOtpRequest{Identifier: phone}, &identityv1.RequestOtpResponse{}, ""), "resource_exhausted")
	wantCode(t, call(t, "VerifyOtp", &identityv1.VerifyOtpRequest{OtpRequestId: otp.OtpRequestId, Code: "000000"}, &identityv1.VerifyOtpResponse{}, ""), "unauthenticated")

	// Sign-up: OTP -> SetPin opens a session and binds the device.
	var v identityv1.VerifyOtpResponse
	mustCall(t, "VerifyOtp", &identityv1.VerifyOtpRequest{OtpRequestId: otp.OtpRequestId, Code: otpFor(t, phone)}, &v, "")
	if !v.IsNewUser || v.PreAuthToken == "" {
		t.Fatalf("expected a new user with a pre-auth token: %v", &v)
	}
	var set identityv1.SetPinResponse
	mustCall(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: v.PreAuthToken, Pin: pin, PreferredLanguage: commonv1.Language_LANGUAGE_AMHARIC, DeviceAttestation: dev.attestation()}, &set, "")
	s := set.Session
	if s.UserId == "" || s.AccessToken == "" || s.RefreshToken == "" {
		t.Fatalf("incomplete session: %v", s)
	}

	// A pre-auth token is single use.
	wantCode(t, call(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: v.PreAuthToken, Pin: pin, DeviceAttestation: dev.attestation()}, &identityv1.SetPinResponse{}, ""), "unauthenticated")

	// Authenticated endpoints need the bearer token.
	wantCode(t, call(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, ""), "unauthenticated")
	wantCode(t, call(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, "garbage"), "unauthenticated")
	var devices identityv1.ListDevicesResponse
	mustCall(t, "ListDevices", &identityv1.ListDevicesRequest{}, &devices, s.AccessToken)
	if len(devices.Devices) != 1 || !devices.Devices[0].IsCurrentDevice {
		t.Fatalf("expected the one bound device: %v", &devices)
	}
	deviceID := devices.Devices[0].DeviceId

	// Refresh rotates; replaying the old token is treated as theft and
	// kills the whole session.
	var r1 identityv1.RefreshTokenResponse
	mustCall(t, "RefreshToken", &identityv1.RefreshTokenRequest{RefreshToken: s.RefreshToken}, &r1, "")
	if r1.Session.RefreshToken == s.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	wantCode(t, call(t, "RefreshToken", &identityv1.RefreshTokenRequest{RefreshToken: s.RefreshToken}, &identityv1.RefreshTokenResponse{}, ""), "unauthenticated")
	wantCode(t, call(t, "RefreshToken", &identityv1.RefreshTokenRequest{RefreshToken: r1.Session.RefreshToken}, &identityv1.RefreshTokenResponse{}, ""), "unauthenticated")
	wantCode(t, call(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, r1.Session.AccessToken), "unauthenticated")

	// Returning user: biometric login with a server challenge.
	var ch identityv1.CreateLoginChallengeResponse
	mustCall(t, "CreateLoginChallenge", &identityv1.CreateLoginChallengeRequest{DeviceId: deviceID}, &ch, "")
	bio := &identityv1.LoginRequest{Credential: &identityv1.LoginRequest_Biometric{Biometric: &identityv1.BiometricCredential{
		DeviceId: deviceID, ChallengeId: ch.ChallengeId, Assertion: ed25519.Sign(dev.priv, ch.Challenge),
	}}}
	var login identityv1.LoginResponse
	mustCall(t, "Login", bio, &login, "")
	if login.Session.UserId != s.UserId {
		t.Fatal("biometric login opened a session for a different user")
	}
	wantCode(t, call(t, "Login", bio, &identityv1.LoginResponse{}, ""), "unauthenticated") // challenge is single use

	// Returning user on a new device: OTP then PIN. A wrong PIN is refused.
	again := verifyPhone(t, phone)
	if again.IsNewUser {
		t.Fatal("second verification should be a returning user")
	}
	wantCode(t, call(t, "Login", pinLogin(again.PreAuthToken, "111111"), &identityv1.LoginResponse{}, ""), "unauthenticated")
	again = verifyPhone(t, phone)
	var pl identityv1.LoginResponse
	mustCall(t, "Login", pinLogin(again.PreAuthToken, pin), &pl, "")

	// Forgot passcode: reset ends every session, new PIN works.
	forgot := verifyPhone(t, phone)
	var reset identityv1.ResetPinResponse
	mustCall(t, "ResetPin", &identityv1.ResetPinRequest{PreAuthToken: forgot.PreAuthToken, NewPin: "739150"}, &reset, "")
	wantCode(t, call(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, pl.Session.AccessToken), "unauthenticated")
	mustCall(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, reset.Session.AccessToken)

	// Signed-in PIN change: needs a token, reports attempts left, then works.
	cp := func(cur, nw, bearer string) (*identityv1.ChangePinResponse, error) {
		var r identityv1.ChangePinResponse
		err := call(t, "ChangePin", &identityv1.ChangePinRequest{CurrentPin: cur, NewPin: nw}, &r, bearer)
		return &r, err
	}
	if _, err := cp("739150", "264801", ""); err == nil {
		t.Fatal("ChangePin must require a session")
	}
	if r, err := cp("000000", "264801", reset.Session.AccessToken); err != nil || r.Status != identityv1.ChangePinStatus_CHANGE_PIN_STATUS_WRONG_CURRENT_PIN || r.AttemptsLeft != 4 {
		t.Fatalf("wrong current: %v %v", r, err)
	}
	if r, err := cp("739150", "123456", reset.Session.AccessToken); err != nil || r.Status != identityv1.ChangePinStatus_CHANGE_PIN_STATUS_WEAK_NEW_PIN {
		t.Fatalf("weak new: %v %v", r, err)
	}
	if r, err := cp("739150", "739150", reset.Session.AccessToken); err != nil || r.Status != identityv1.ChangePinStatus_CHANGE_PIN_STATUS_SAME_AS_CURRENT {
		t.Fatalf("same: %v %v", r, err)
	}
	if r, err := cp("739150", "264801", reset.Session.AccessToken); err != nil || r.Status != identityv1.ChangePinStatus_CHANGE_PIN_STATUS_CHANGED {
		t.Fatalf("change: %v %v", r, err)
	}
	mustCall(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, reset.Session.AccessToken) // this session survives
	again = verifyPhone(t, phone)
	wantCode(t, call(t, "Login", pinLogin(again.PreAuthToken, "739150"), &identityv1.LoginResponse{}, ""), "unauthenticated") // old PIN is dead
	again = verifyPhone(t, phone)
	mustCall(t, "Login", pinLogin(again.PreAuthToken, "264801"), &identityv1.LoginResponse{}, "") // new one works

	// Freeze is immediate: the access token dies on the next request.
	mustCall(t, "FreezeAccount", &identityv1.FreezeAccountRequest{Reason: "e2e"}, &identityv1.FreezeAccountResponse{}, reset.Session.AccessToken)
	wantCode(t, call(t, "ListDevices", &identityv1.ListDevicesRequest{}, &identityv1.ListDevicesResponse{}, reset.Session.AccessToken), "unauthenticated")
}

func pinLogin(preAuth, pin string) *identityv1.LoginRequest {
	return &identityv1.LoginRequest{Credential: &identityv1.LoginRequest_Pin{Pin: &identityv1.PinCredential{PreAuthToken: preAuth, Pin: pin}}}
}

func TestPINLockout(t *testing.T) {
	phone := fmt.Sprintf("+3196%08d", time.Now().UnixNano()%100000000)
	v := verifyPhone(t, phone)
	var set identityv1.SetPinResponse
	mustCall(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: v.PreAuthToken, Pin: "482916", DeviceAttestation: newDevice(t).attestation()}, &set, "")

	// Four wrong PINs are plain rejections; the fifth trips the lockout.
	for i := 0; i < 5; i++ {
		want := "unauthenticated"
		if i == 4 {
			want = "resource_exhausted"
		}
		tok := verifyPhone(t, phone)
		wantCode(t, call(t, "Login", pinLogin(tok.PreAuthToken, "111111"), &identityv1.LoginResponse{}, ""), want)
	}
	// Now locked: even the right PIN is refused, with a distinct, retryable status.
	tok := verifyPhone(t, phone)
	wantCode(t, call(t, "Login", pinLogin(tok.PreAuthToken, "482916"), &identityv1.LoginResponse{}, ""), "resource_exhausted")
}

func TestWeakPINAndBadAttestationRejected(t *testing.T) {
	phone := fmt.Sprintf("+3195%08d", time.Now().UnixNano()%100000000)
	v := verifyPhone(t, phone)
	err := call(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: v.PreAuthToken, Pin: "123456", DeviceAttestation: newDevice(t).attestation()}, &identityv1.SetPinResponse{}, "")
	if err == nil {
		t.Fatal("weak PIN accepted")
	}
	forged := newDevice(t).attestation()
	forged.AttestationObject = make([]byte, 64)
	v = verifyPhone(t, phone)
	if call(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: v.PreAuthToken, Pin: "482916", DeviceAttestation: forged}, &identityv1.SetPinResponse{}, "") == nil {
		t.Fatal("forged attestation accepted")
	}
}

// A phone belongs to one account: a second sign-up from the same device is
// refused with a clear code, and does not use up the person's one-time sign-in.
func TestASecondAccountOnTheSameDeviceIsRefusedClearly(t *testing.T) {
	stamp := time.Now().UnixNano() % 100000000
	dev := newDevice(t)

	first := verifyPhone(t, fmt.Sprintf("+3196%08d", stamp))
	mustCall(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: first.PreAuthToken, Pin: "482916", DeviceAttestation: dev.attestation()}, &identityv1.SetPinResponse{}, "")

	second := verifyPhone(t, fmt.Sprintf("+3197%08d", stamp))
	wantCode(t, call(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: second.PreAuthToken, Pin: "482916", DeviceAttestation: dev.attestation()}, &identityv1.SetPinResponse{}, ""), "failed_precondition")
	// The sign-in was not spent: a device of their own finishes it.
	mustCall(t, "SetPin", &identityv1.SetPinRequest{PreAuthToken: second.PreAuthToken, Pin: "482916", DeviceAttestation: newDevice(t).attestation()}, &identityv1.SetPinResponse{}, "")
}
