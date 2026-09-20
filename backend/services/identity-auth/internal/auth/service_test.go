package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/borderless/backend/services/identity-auth/internal/attest"
	"github.com/borderless/backend/services/identity-auth/internal/otp"
	"github.com/borderless/backend/services/identity-auth/internal/token"
)

const (
	testIdentifier = "+436601234567"
	goodPIN        = "482915"
)

type captureSender struct{ code string }

func (c *captureSender) Send(_ context.Context, _, code string) error {
	c.code = code
	return nil
}

// world is a Service wired to in-memory fakes with a controllable clock.
type world struct {
	t      *testing.T
	svc    *Service
	store  *memStore
	sender *captureSender
	now    time.Time
	ids    int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, store: newMemStore(), sender: &captureSender{}, now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	priv, err := token.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return w.now }
	w.svc = New(w.store, token.NewSigner(priv, clock), otp.NewHasher([]byte("test-secret")), w.sender, attest.SimulatedVerifier{})
	w.svc.Now = clock
	w.svc.NewID = func() string { w.ids++; return "id-" + strconv.Itoa(w.ids) }
	return w
}

func (w *world) advance(d time.Duration) { w.now = w.now.Add(d) }

type device struct {
	priv ed25519.PrivateKey
	pub  string
}

func newDevice(t *testing.T) device {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return device{priv: priv, pub: base64.StdEncoding.EncodeToString(pub)}
}

func (d device) attestation() attest.Attestation {
	return attest.Attestation{
		Platform: attest.PlatformIOS, PublicKey: d.pub,
		Object: ed25519.Sign(d.priv, attest.AttestedStatement(attest.PlatformIOS, d.pub)),
	}
}

// preAuth runs RequestOTP + VerifyOTP for identifier.
func (w *world) preAuth(identifier string) (string, bool) {
	w.t.Helper()
	id, _, err := w.svc.RequestOTP(context.Background(), identifier)
	if err != nil {
		w.t.Fatalf("RequestOTP() error = %v", err)
	}
	pre, isNew, err := w.svc.VerifyOTP(context.Background(), id, w.sender.code)
	if err != nil {
		w.t.Fatalf("VerifyOTP() error = %v", err)
	}
	return pre, isNew
}

// onboard creates an account and returns its tokens and device.
func (w *world) onboard() (Tokens, device) {
	w.t.Helper()
	pre, isNew := w.preAuth(testIdentifier)
	if !isNew {
		w.t.Fatal("expected a new user")
	}
	d := newDevice(w.t)
	tk, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: goodPIN, Attestation: d.attestation(), DeviceName: "iPhone"})
	if err != nil {
		w.t.Fatalf("SetPin() error = %v", err)
	}
	return tk, d
}

func (w *world) active(access string) bool {
	w.t.Helper()
	_, ok, err := w.svc.Introspect(context.Background(), access)
	if err != nil {
		w.t.Fatalf("Introspect() error = %v", err)
	}
	return ok
}

// ---- one-time codes ----

func TestRequestOTP_ResendCooldown(t *testing.T) {
	w := newWorld(t)
	if _, _, err := w.svc.RequestOTP(context.Background(), testIdentifier); err != nil {
		t.Fatalf("first RequestOTP() error = %v", err)
	}
	if _, _, err := w.svc.RequestOTP(context.Background(), testIdentifier); !errors.Is(err, ErrTooManyRequests) {
		t.Fatalf("immediate second RequestOTP() error = %v, want ErrTooManyRequests", err)
	}
	w.advance(ResendCooldown + time.Second)
	if _, _, err := w.svc.RequestOTP(context.Background(), testIdentifier); err != nil {
		t.Fatalf("RequestOTP() after cooldown error = %v", err)
	}
}

func TestVerifyOTP_WrongCodeFiveTimesBurnsTheCodeEvenIfThenCorrect(t *testing.T) {
	w := newWorld(t)
	id, _, _ := w.svc.RequestOTP(context.Background(), testIdentifier)
	right := w.sender.code
	wrong := "000000"
	if right == wrong {
		wrong = "000001"
	}
	for i := 0; i < OTPMaxAttempts; i++ {
		if _, _, err := w.svc.VerifyOTP(context.Background(), id, wrong); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong code #%d error = %v", i+1, err)
		}
	}
	if _, _, err := w.svc.VerifyOTP(context.Background(), id, right); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("correct code after %d wrong guesses error = %v, want ErrInvalidCredentials (the code is burned)", OTPMaxAttempts, err)
	}
}

func TestVerifyOTP_SingleUse(t *testing.T) {
	w := newWorld(t)
	id, _, _ := w.svc.RequestOTP(context.Background(), testIdentifier)
	code := w.sender.code
	if _, _, err := w.svc.VerifyOTP(context.Background(), id, code); err != nil {
		t.Fatalf("first VerifyOTP() error = %v", err)
	}
	if _, _, err := w.svc.VerifyOTP(context.Background(), id, code); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("replayed VerifyOTP() error = %v, want ErrInvalidCredentials", err)
	}
}

func TestVerifyOTP_Expired(t *testing.T) {
	w := newWorld(t)
	id, _, _ := w.svc.RequestOTP(context.Background(), testIdentifier)
	w.advance(OTPTTL + time.Second)
	if _, _, err := w.svc.VerifyOTP(context.Background(), id, w.sender.code); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("VerifyOTP() after expiry error = %v, want ErrInvalidCredentials", err)
	}
}

func TestVerifyOTP_UnknownRequestLooksLikeAWrongCode(t *testing.T) {
	w := newWorld(t)
	if _, _, err := w.svc.VerifyOTP(context.Background(), "nope", "123456"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("VerifyOTP(unknown) error = %v, want the same ErrInvalidCredentials as a wrong code", err)
	}
}

// ---- onboarding ----

func TestSetPin_CreatesAccountBindsDeviceAndOpensSession(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()

	if tk.AccessToken == "" || tk.RefreshToken == "" || tk.DeviceID == "" {
		t.Fatalf("incomplete tokens: %+v", tk)
	}
	if !w.active(tk.AccessToken) {
		t.Fatal("freshly issued access token is not active")
	}
	stored := w.store.devices[tk.DeviceID]
	if base64.StdEncoding.EncodeToString(stored.PublicKey) != d.pub {
		t.Fatal("the bound device key is not the attested key")
	}
	if u := w.store.users[tk.UserID]; u.PinHash == "" || u.PinHash == goodPIN {
		t.Fatalf("stored PIN hash = %q, want an argon2 hash, never the PIN", u.PinHash)
	}
}

func TestSetPin_ForgedAttestation_RejectedAndNoAccountCreated(t *testing.T) {
	w := newWorld(t)
	pre, _ := w.preAuth(testIdentifier)
	victim, attacker := newDevice(t), newDevice(t)
	// The attacker submits the victim's public key with their own signature.
	forged := attest.Attestation{
		Platform: attest.PlatformIOS, PublicKey: victim.pub,
		Object: ed25519.Sign(attacker.priv, attest.AttestedStatement(attest.PlatformIOS, victim.pub)),
	}

	_, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: goodPIN, Attestation: forged})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("SetPin(forged) error = %v, want ErrInvalidCredentials", err)
	}
	if len(w.store.users) != 0 || len(w.store.devices) != 0 {
		t.Fatal("a forged attestation left an account or device behind")
	}
	// The pre-auth token was not burned by the forgery, so the real
	// device can still finish onboarding.
	if _, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: goodPIN, Attestation: victim.attestation()}); err != nil {
		t.Fatalf("SetPin(genuine) after a forged attempt error = %v", err)
	}
}

func TestSetPin_WeakPIN_Rejected(t *testing.T) {
	w := newWorld(t)
	pre, _ := w.preAuth(testIdentifier)
	d := newDevice(t)
	if _, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: "123456", Attestation: d.attestation()}); err == nil {
		t.Fatal("SetPin(123456) error = nil, want a weak-PIN rejection")
	}
}

func TestSetPin_PreAuthIsSingleUse(t *testing.T) {
	w := newWorld(t)
	pre, _ := w.preAuth(testIdentifier)
	d := newDevice(t)
	if _, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: goodPIN, Attestation: d.attestation()}); err != nil {
		t.Fatalf("first SetPin() error = %v", err)
	}
	if _, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: pre, PIN: "739184", Attestation: newDevice(t).attestation()}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("replayed SetPin() error = %v, want ErrInvalidCredentials", err)
	}
}

// ---- PIN login ----

func loginPre(w *world) string {
	w.t.Helper()
	w.advance(ResendCooldown + time.Second)
	pre, isNew := w.preAuth(testIdentifier)
	if isNew {
		w.t.Fatal("expected an existing user")
	}
	return pre
}

func TestLoginPIN_Success(t *testing.T) {
	w := newWorld(t)
	w.onboard()
	tk, err := w.svc.LoginPIN(context.Background(), loginPre(w), goodPIN)
	if err != nil {
		t.Fatalf("LoginPIN() error = %v", err)
	}
	if !w.active(tk.AccessToken) {
		t.Fatal("login access token is not active")
	}
	if tk.DeviceID != "" {
		t.Fatal("a PIN-only session should not claim a device")
	}
}

func TestLoginPIN_TypoDoesNotBurnPreAuth_ButFiveWrongLocksTheAccount(t *testing.T) {
	w := newWorld(t)
	w.onboard()
	pre := loginPre(w)

	if _, err := w.svc.LoginPIN(context.Background(), pre, "999998"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("first wrong PIN error = %v, want ErrInvalidCredentials", err)
	}
	for i := 1; i < MaxPinAttempts-1; i++ {
		_, _ = w.svc.LoginPIN(context.Background(), pre, "999998")
	}
	if _, err := w.svc.LoginPIN(context.Background(), pre, "999998"); !errors.Is(err, ErrLocked) {
		t.Fatalf("attempt #%d error = %v, want ErrLocked", MaxPinAttempts, err)
	}
	// Locked means even the right PIN is refused until the lock lapses.
	if _, err := w.svc.LoginPIN(context.Background(), pre, goodPIN); !errors.Is(err, ErrLocked) {
		t.Fatalf("correct PIN while locked error = %v, want ErrLocked", err)
	}
	w.advance(PinLockDuration + time.Second)
	pre2 := loginPre(w)
	if _, err := w.svc.LoginPIN(context.Background(), pre2, goodPIN); err != nil {
		t.Fatalf("correct PIN after the lock lapsed error = %v", err)
	}
}

func TestLoginPIN_PreAuthSpentOnSuccess(t *testing.T) {
	w := newWorld(t)
	w.onboard()
	pre := loginPre(w)
	if _, err := w.svc.LoginPIN(context.Background(), pre, goodPIN); err != nil {
		t.Fatalf("LoginPIN() error = %v", err)
	}
	if _, err := w.svc.LoginPIN(context.Background(), pre, goodPIN); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("replayed LoginPIN() error = %v, want ErrInvalidCredentials", err)
	}
}

func TestLoginPIN_NewUserPreAuthCannotLogIn(t *testing.T) {
	w := newWorld(t)
	pre, isNew := w.preAuth(testIdentifier)
	if !isNew {
		t.Fatal("setup: expected a new user")
	}
	if _, err := w.svc.LoginPIN(context.Background(), pre, goodPIN); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("LoginPIN(new-user pre-auth) error = %v, want ErrInvalidCredentials", err)
	}
}

// ---- biometric login ----

func (w *world) biometric(d device, deviceID string) (Tokens, error) {
	w.t.Helper()
	ch, err := w.svc.CreateLoginChallenge(context.Background(), deviceID)
	if err != nil {
		w.t.Fatalf("CreateLoginChallenge() error = %v", err)
	}
	return w.svc.LoginBiometric(context.Background(), deviceID, ch.ID, ed25519.Sign(d.priv, ch.Bytes))
}

func TestLoginBiometric_Success(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()
	got, err := w.biometric(d, tk.DeviceID)
	if err != nil {
		t.Fatalf("LoginBiometric() error = %v", err)
	}
	if got.DeviceID != tk.DeviceID || !w.active(got.AccessToken) {
		t.Fatalf("unexpected result %+v", got)
	}
}

func TestLoginBiometric_ReplayedAssertionRejected(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()
	ch, _ := w.svc.CreateLoginChallenge(context.Background(), tk.DeviceID)
	sig := ed25519.Sign(d.priv, ch.Bytes)

	if _, err := w.svc.LoginBiometric(context.Background(), tk.DeviceID, ch.ID, sig); err != nil {
		t.Fatalf("first LoginBiometric() error = %v", err)
	}
	if _, err := w.svc.LoginBiometric(context.Background(), tk.DeviceID, ch.ID, sig); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("replayed assertion error = %v, want ErrInvalidCredentials (challenges are single-use)", err)
	}
}

func TestLoginBiometric_WrongKeyRejectedAndBurnsChallenge(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()
	ch, _ := w.svc.CreateLoginChallenge(context.Background(), tk.DeviceID)

	attacker := newDevice(t)
	if _, err := w.svc.LoginBiometric(context.Background(), tk.DeviceID, ch.ID, ed25519.Sign(attacker.priv, ch.Bytes)); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong-key assertion error = %v, want ErrInvalidCredentials", err)
	}
	// One try per challenge: even the legitimate signature no longer works on it.
	if _, err := w.svc.LoginBiometric(context.Background(), tk.DeviceID, ch.ID, ed25519.Sign(d.priv, ch.Bytes)); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("legitimate assertion on a burnt challenge error = %v, want ErrInvalidCredentials", err)
	}
}

func TestLoginBiometric_ChallengeBoundToItsDeviceAndExpires(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()

	ch, _ := w.svc.CreateLoginChallenge(context.Background(), tk.DeviceID)
	if _, err := w.svc.LoginBiometric(context.Background(), "some-other-device", ch.ID, ed25519.Sign(d.priv, ch.Bytes)); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("challenge used for another device error = %v, want ErrInvalidCredentials", err)
	}

	ch2, _ := w.svc.CreateLoginChallenge(context.Background(), tk.DeviceID)
	w.advance(LoginChallengeTTL + time.Second)
	if _, err := w.svc.LoginBiometric(context.Background(), tk.DeviceID, ch2.ID, ed25519.Sign(d.priv, ch2.Bytes)); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expired challenge error = %v, want ErrInvalidCredentials", err)
	}
}

func TestLoginBiometric_RevokedDeviceRejected(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()
	if err := w.svc.RevokeDevice(context.Background(), tk.UserID, tk.DeviceID); err != nil {
		t.Fatalf("RevokeDevice() error = %v", err)
	}
	if _, err := w.biometric(d, tk.DeviceID); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("LoginBiometric(revoked device) error = %v, want ErrInvalidCredentials", err)
	}
}

// ---- refresh rotation ----

func TestRefresh_RotatesAndReturnsNewTokens(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	next, err := w.svc.Refresh(context.Background(), tk.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if next.RefreshToken == tk.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	if next.SessionID != tk.SessionID || !w.active(next.AccessToken) {
		t.Fatalf("rotated tokens invalid: %+v", next)
	}
}

func TestRefresh_ReuseOfSpentTokenRevokesTheWholeSession(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	fresh, err := w.svc.Refresh(context.Background(), tk.RefreshToken)
	if err != nil {
		t.Fatalf("first Refresh() error = %v", err)
	}

	// Someone presents the already-spent original token.
	if _, err := w.svc.Refresh(context.Background(), tk.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("reused refresh token error = %v, want ErrUnauthenticated", err)
	}
	// The legitimate holder's newer token, and access token, are now dead too.
	if _, err := w.svc.Refresh(context.Background(), fresh.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("descendant refresh token after reuse error = %v, want ErrUnauthenticated", err)
	}
	if w.active(fresh.AccessToken) {
		t.Fatal("access token of a session revoked by reuse detection is still active")
	}
}

func TestRefresh_ExpiredOrUnknownRejected(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	if _, err := w.svc.Refresh(context.Background(), "bogus"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Refresh(unknown) error = %v", err)
	}
	w.advance(RefreshTokenTTL + time.Hour)
	if _, err := w.svc.Refresh(context.Background(), tk.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Refresh(expired) error = %v", err)
	}
}

// ---- freeze: the acceptance criteria ----

func TestFreeze_KillsEverythingImmediately_NotAtTokenExpiry(t *testing.T) {
	w := newWorld(t)
	tk, d := w.onboard()
	if !w.active(tk.AccessToken) {
		t.Fatal("setup: token should start active")
	}

	if err := w.svc.Freeze(context.Background(), tk.UserID); err != nil {
		t.Fatalf("Freeze() error = %v", err)
	}

	// No time has passed: the access token is nowhere near expiry, yet dead.
	if w.active(tk.AccessToken) {
		t.Fatal("access token still active immediately after Freeze — revocation must not wait for the token TTL")
	}
	if _, err := w.svc.Refresh(context.Background(), tk.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Refresh after Freeze error = %v, want ErrUnauthenticated", err)
	}
	if _, err := w.biometric(d, tk.DeviceID); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("biometric login after Freeze error = %v, want ErrInvalidCredentials (device revoked)", err)
	}
	if devs, _ := w.svc.ListDevices(context.Background(), tk.UserID); len(devs) != 0 {
		t.Fatalf("frozen account still lists %d device(s)", len(devs))
	}
	if _, err := w.svc.LoginPIN(context.Background(), loginPre(w), goodPIN); !errors.Is(err, ErrAccountFrozen) {
		t.Fatalf("PIN login after Freeze error = %v, want ErrAccountFrozen", err)
	}
}

func TestFreeze_OnlyAffectsThatUser(t *testing.T) {
	w := newWorld(t)
	a, _ := w.onboard()

	w.advance(ResendCooldown + time.Second)
	preB, _ := w.preAuth("+436609999999")
	b, err := w.svc.SetPin(context.Background(), SetPinInput{PreAuthToken: preB, PIN: "739184", Attestation: newDevice(t).attestation()})
	if err != nil {
		t.Fatalf("second SetPin() error = %v", err)
	}

	if err := w.svc.Freeze(context.Background(), a.UserID); err != nil {
		t.Fatal(err)
	}
	if !w.active(b.AccessToken) {
		t.Fatal("freezing one user deactivated another user's session")
	}
}

// ---- introspection ----

func TestIntrospect_ExpiredAndGarbageTokensInactive(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	if w.active("garbage") {
		t.Fatal("garbage token reported active")
	}
	w.advance(token.AccessTokenTTL + time.Minute)
	if w.active(tk.AccessToken) {
		t.Fatal("expired access token reported active")
	}
}

// ---- devices ----

func TestRevokeDevice_EndsThatDevicesSessions_NotOthers(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()

	extra := newDevice(t)
	extraID, err := w.svc.RegisterDevice(context.Background(), tk.UserID, extra.attestation(), "iPad")
	if err != nil {
		t.Fatalf("RegisterDevice() error = %v", err)
	}
	bio, err := w.biometric(extra, extraID)
	if err != nil {
		t.Fatalf("biometric on new device error = %v", err)
	}

	if err := w.svc.RevokeDevice(context.Background(), tk.UserID, extraID); err != nil {
		t.Fatalf("RevokeDevice() error = %v", err)
	}
	if w.active(bio.AccessToken) {
		t.Fatal("session of the revoked device is still active")
	}
	if !w.active(tk.AccessToken) {
		t.Fatal("revoking one device killed the user's other session")
	}
}

func TestRevokeDevice_CannotRevokeSomeoneElsesDevice(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	if err := w.svc.RevokeDevice(context.Background(), "another-user", tk.DeviceID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevokeDevice(other user's device) error = %v, want ErrNotFound", err)
	}
}

func TestRegisterDevice_ForgedAttestationRejected(t *testing.T) {
	w := newWorld(t)
	tk, _ := w.onboard()
	a, b := newDevice(t), newDevice(t)
	forged := attest.Attestation{Platform: attest.PlatformAndroid, PublicKey: a.pub, Object: ed25519.Sign(b.priv, attest.AttestedStatement(attest.PlatformAndroid, a.pub))}
	if _, err := w.svc.RegisterDevice(context.Background(), tk.UserID, forged, "x"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("RegisterDevice(forged) error = %v, want ErrInvalidCredentials", err)
	}
}
