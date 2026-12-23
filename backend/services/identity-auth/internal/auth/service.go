package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/services/identity-auth/internal/apple"
	"github.com/borderless/backend/services/identity-auth/internal/attest"
	"github.com/borderless/backend/services/identity-auth/internal/otp"
	"github.com/borderless/backend/services/identity-auth/internal/pin"
	"github.com/borderless/backend/services/identity-auth/internal/token"
)

// Service implements the identity flows.
type Service struct {
	Store  Store
	Signer *token.Signer
	OTP    otp.Hasher
	Sender otp.Sender
	Attest attest.Verifier
	// Apple verifies Sign in with Apple tokens; nil disables that method.
	Apple AppleVerifier
	// ResendCooldown overrides the default OTP resend cooldown. Zero means
	// the default; only development shortens it (see main.go).
	ResendCooldown time.Duration
	Now            func() time.Time
	NewID          func() string
	Random         func(n int) ([]byte, error)
}

// New returns a Service with production defaults for the clock, IDs
// and randomness; tests override the exported fields.
func New(store Store, signer *token.Signer, hasher otp.Hasher, sender otp.Sender, verifier attest.Verifier) *Service {
	return &Service{
		Store: store, Signer: signer, OTP: hasher, Sender: sender, Attest: verifier,
		Now:    time.Now,
		NewID:  uuid.NewString,
		Random: randomBytes,
	}
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("auth: read randomness: %w", err)
	}
	return b, nil
}

func hashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// newOpaqueToken returns a random 256-bit token and its storage hash.
// Only the hash is ever persisted, so a database leak yields no usable
// token; 256 random bits need no slow hash, unlike a PIN.
func (s *Service) newOpaqueToken() (raw string, hash []byte, err error) {
	b, err := s.Random(32)
	if err != nil {
		return "", nil, err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, hashToken(raw), nil
}

// AppleVerifier validates a Sign in with Apple identity token.
type AppleVerifier interface {
	Verify(ctx context.Context, idToken, rawNonce string) (apple.Identity, error)
}

func (s *Service) resendCooldown() time.Duration {
	if s.ResendCooldown > 0 {
		return s.ResendCooldown
	}
	return ResendCooldown
}

// RequestOTP issues a one-time code for identifier and delivers it. It
// behaves identically whether or not an account exists, so it can't be
// used to discover who has one.
func (s *Service) RequestOTP(ctx context.Context, identifier string) (requestID string, resendAfter time.Duration, err error) {
	identifier = NormalizeIdentifier(identifier)
	now := s.Now()

	if last, found, err := s.Store.LatestOTPRequest(ctx, identifier); err != nil {
		return "", 0, err
	} else if found && now.Sub(last.CreatedAt) < s.resendCooldown() {
		return "", 0, ErrTooManyRequests
	}

	code, err := otp.GenerateCode()
	if err != nil {
		return "", 0, err
	}
	id := s.NewID()
	if err := s.Store.CreateOTPRequest(ctx, OTPRequest{
		ID: id, Identifier: identifier, CodeHash: s.OTP.Hash(id, code),
		ExpiresAt: now.Add(OTPTTL), CreatedAt: now,
	}); err != nil {
		return "", 0, err
	}
	if err := s.Sender.Send(ctx, identifier, code); err != nil {
		return "", 0, fmt.Errorf("auth: deliver code: %w", err)
	}
	return id, s.resendCooldown(), nil
}

// VerifyOTP checks a code and, if right, returns a pre-auth token and
// whether the identifier is new. Wrong guesses are counted per request
// and burn it at OTPMaxAttempts, capping guessing at 5 in a million.
func (s *Service) VerifyOTP(ctx context.Context, requestID, code string) (preAuth string, isNewUser bool, err error) {
	now := s.Now()

	req, found, err := s.Store.GetOTPRequest(ctx, requestID)
	if err != nil {
		return "", false, err
	}
	if !found || req.Consumed || now.After(req.ExpiresAt) || req.Attempts >= OTPMaxAttempts {
		return "", false, ErrInvalidCredentials
	}
	if !s.OTP.Equal(req.ID, code, req.CodeHash) {
		if _, err := s.Store.RecordOTPFailure(ctx, req.ID); err != nil {
			return "", false, err
		}
		return "", false, ErrInvalidCredentials
	}
	if ok, err := s.Store.ConsumeOTPRequest(ctx, req.ID, now); err != nil {
		return "", false, err
	} else if !ok {
		return "", false, ErrInvalidCredentials
	}

	return s.issuePreAuth(ctx, req.Identifier, now)
}

// issuePreAuth mints the single-use token that proves an identifier was
// just verified, by whichever method. Every verification path ends here,
// so SetPin, LoginPIN and ResetPin never care how the user proved who
// they are.
func (s *Service) issuePreAuth(ctx context.Context, identifier string, now time.Time) (string, bool, error) {
	_, exists, err := s.Store.UserByIdentifier(ctx, identifier)
	if err != nil {
		return "", false, err
	}
	raw, hash, err := s.newOpaqueToken()
	if err != nil {
		return "", false, err
	}
	if err := s.Store.CreatePreAuth(ctx, PreAuth{
		TokenHash: hash, Identifier: identifier, IsNewUser: !exists, ExpiresAt: now.Add(PreAuthTTL),
	}); err != nil {
		return "", false, err
	}
	return raw, !exists, nil
}

// VerifyApple is the Sign in with Apple counterpart of VerifyOTP. The
// account identifier is "apple:<subject>"; it never collides with a
// phone or email, so the two methods make separate accounts (linking them
// is a deliberate future feature, not an accident of string matching).
func (s *Service) VerifyApple(ctx context.Context, idToken, rawNonce string) (preAuth string, isNewUser bool, err error) {
	if s.Apple == nil {
		return "", false, ErrUnsupported
	}
	identity, err := s.Apple.Verify(ctx, idToken, rawNonce)
	if err != nil {
		return "", false, ErrInvalidCredentials
	}
	return s.issuePreAuth(ctx, NormalizeIdentifier("apple:"+identity.Subject), s.Now())
}

// ResetPin lets a returning user who forgot their PIN set a new one after
// re-verifying. It ends every other session (a thief holding an old one
// loses it), clears the lockout, and opens a fresh PIN-only session.
func (s *Service) ResetPin(ctx context.Context, preAuthToken, newPIN string) (Tokens, error) {
	now := s.Now()

	// Validate first so a weak PIN doesn't burn the single-use token.
	if err := pin.Validate(newPIN); err != nil {
		return Tokens{}, err
	}
	pre, found, err := s.Store.GetPreAuth(ctx, hashToken(preAuthToken), now)
	if err != nil {
		return Tokens{}, err
	}
	if !found || pre.IsNewUser {
		return Tokens{}, ErrInvalidCredentials
	}
	user, found, err := s.Store.UserByIdentifier(ctx, pre.Identifier)
	if err != nil {
		return Tokens{}, err
	}
	if !found {
		return Tokens{}, ErrInvalidCredentials
	}
	if user.Status == StatusFrozen {
		return Tokens{}, ErrAccountFrozen
	}
	pinHash, err := pin.Hash(newPIN)
	if err != nil {
		return Tokens{}, err
	}
	if ok, err := s.Store.SpendPreAuth(ctx, hashToken(preAuthToken), now); err != nil {
		return Tokens{}, err
	} else if !ok {
		return Tokens{}, ErrInvalidCredentials
	}
	if err := s.Store.ResetPin(ctx, user.ID, pinHash, now); err != nil {
		return Tokens{}, err
	}
	return s.openSession(ctx, user.ID, "")
}

// ChangePinStatus is the outcome of a signed-in PIN change.
type ChangePinStatus int

// ChangePinStatus values.
const (
	PinChanged ChangePinStatus = iota
	PinWrongCurrent
	PinLocked
	PinWeakNew
	PinSameAsCurrent
)

// ChangePinResult carries what the app needs to explain a refusal.
type ChangePinResult struct {
	Status       ChangePinStatus
	AttemptsLeft int           // PinWrongCurrent only
	RetryAfter   time.Duration // PinLocked only
}

// ChangePin changes the PIN of a signed-in user. The current PIN is
// verified here and shares login's failure counter and lockout, so this
// endpoint cannot be used to guess the PIN past the limit. On success it
// ends every other session (a thief holding one loses it) and keeps the
// caller's. Refusals are results, not errors, so the app can show
// "2 attempts left" or when the lock ends.
func (s *Service) ChangePin(ctx context.Context, userID, sessionID, current, next string) (ChangePinResult, error) {
	now := s.Now()

	user, found, err := s.Store.UserByID(ctx, userID)
	if err != nil {
		return ChangePinResult{}, err
	}
	if !found {
		return ChangePinResult{}, ErrUnauthenticated
	}
	if user.Status == StatusFrozen {
		return ChangePinResult{}, ErrAccountFrozen
	}
	if user.LockedUntil != nil && now.Before(*user.LockedUntil) {
		return ChangePinResult{Status: PinLocked, RetryAfter: user.LockedUntil.Sub(now)}, nil
	}

	ok, err := pin.Verify(current, user.PinHash)
	if err != nil {
		return ChangePinResult{}, err
	}
	if !ok {
		lockedUntil, err := s.Store.RecordPinFailure(ctx, user.ID, MaxPinAttempts, PinLockDuration, now)
		if err != nil {
			return ChangePinResult{}, err
		}
		if lockedUntil != nil {
			return ChangePinResult{Status: PinLocked, RetryAfter: lockedUntil.Sub(now)}, nil
		}
		return ChangePinResult{Status: PinWrongCurrent, AttemptsLeft: max(MaxPinAttempts-user.PinFailures-1, 0)}, nil
	}

	// The caller proved they know the current PIN, so a refusal about the
	// new one is safe to explain and does not count as a failure.
	if next == current {
		return ChangePinResult{Status: PinSameAsCurrent}, nil
	}
	if err := pin.Validate(next); err != nil {
		return ChangePinResult{Status: PinWeakNew}, nil //nolint:nilerr // a weak PIN is a result, not a failure
	}
	hash, err := pin.Hash(next)
	if err != nil {
		return ChangePinResult{}, err
	}
	if err := s.Store.UpdatePinHash(ctx, user.ID, hash, sessionID, now); err != nil {
		return ChangePinResult{}, err
	}
	return ChangePinResult{Status: PinChanged}, nil
}

// SetPinInput is everything onboarding needs beyond the pre-auth token.
type SetPinInput struct {
	PreAuthToken string
	PIN          string
	Language     int32
	Attestation  attest.Attestation
	DeviceName   string
}

// SetPin completes onboarding: it creates the account with a hashed
// PIN, binds the device, and opens the first session.
func (s *Service) SetPin(ctx context.Context, in SetPinInput) (Tokens, error) {
	now := s.Now()

	if err := pin.Validate(in.PIN); err != nil {
		return Tokens{}, err
	}
	pre, found, err := s.Store.GetPreAuth(ctx, hashToken(in.PreAuthToken), now)
	if err != nil {
		return Tokens{}, err
	}
	if !found || !pre.IsNewUser {
		return Tokens{}, ErrInvalidCredentials
	}
	pub, err := s.Attest.Verify(in.Attestation)
	if err != nil {
		return Tokens{}, ErrInvalidCredentials
	}
	// Check before spending the one-time sign-in, so a device that is already
	// bound to another account doesn't also cost the person a new code.
	if used, err := s.Store.DeviceKeyInUse(ctx, []byte(pub)); err != nil {
		return Tokens{}, err
	} else if used {
		return Tokens{}, ErrDeviceAlreadyRegistered
	}
	pinHash, err := pin.Hash(in.PIN)
	if err != nil {
		return Tokens{}, err
	}
	if ok, err := s.Store.SpendPreAuth(ctx, hashToken(in.PreAuthToken), now); err != nil {
		return Tokens{}, err
	} else if !ok {
		return Tokens{}, ErrInvalidCredentials
	}

	acct := NewAccount{
		User:    User{ID: s.NewID(), Identifier: pre.Identifier, PinHash: pinHash, Language: in.Language, Status: StatusActive},
		Device:  Device{ID: s.NewID(), Platform: in.Attestation.Platform, DisplayName: in.DeviceName, PublicKey: pub, LastSeenAt: now},
		Session: Session{ID: s.NewID()},
	}
	acct.Device.UserID = acct.User.ID
	acct.Session.UserID = acct.User.ID
	acct.Session.DeviceID = acct.Device.ID

	rawRefresh, refreshHash, err := s.newOpaqueToken()
	if err != nil {
		return Tokens{}, err
	}
	acct.Refresh = RefreshToken{ID: s.NewID(), SessionID: acct.Session.ID, TokenHash: refreshHash, ExpiresAt: now.Add(RefreshTokenTTL)}

	if err := s.Store.CreateAccount(ctx, acct); err != nil {
		return Tokens{}, err
	}
	return s.tokens(acct.User.ID, acct.Session.ID, acct.Device.ID, rawRefresh)
}

// LoginPIN authenticates a returning user with the pre-auth token from
// an OTP step and their PIN. Failures are counted per account and lock
// it at MaxPinAttempts; the pre-auth token stays usable across wrong
// attempts (so a typo doesn't force a new SMS) precisely because the
// lockout is what bounds guessing.
func (s *Service) LoginPIN(ctx context.Context, preAuthToken, pinAttempt string) (Tokens, error) {
	now := s.Now()

	pre, found, err := s.Store.GetPreAuth(ctx, hashToken(preAuthToken), now)
	if err != nil {
		return Tokens{}, err
	}
	if !found || pre.IsNewUser {
		return Tokens{}, ErrInvalidCredentials
	}
	user, found, err := s.Store.UserByIdentifier(ctx, pre.Identifier)
	if err != nil {
		return Tokens{}, err
	}
	if !found {
		return Tokens{}, ErrInvalidCredentials
	}
	if user.LockedUntil != nil && now.Before(*user.LockedUntil) {
		return Tokens{}, ErrLocked
	}

	ok, err := pin.Verify(pinAttempt, user.PinHash)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		lockedUntil, err := s.Store.RecordPinFailure(ctx, user.ID, MaxPinAttempts, PinLockDuration, now)
		if err != nil {
			return Tokens{}, err
		}
		if lockedUntil != nil {
			return Tokens{}, ErrLocked
		}
		return Tokens{}, ErrInvalidCredentials
	}
	if user.Status == StatusFrozen {
		return Tokens{}, ErrAccountFrozen
	}
	if ok, err := s.Store.SpendPreAuth(ctx, hashToken(preAuthToken), now); err != nil {
		return Tokens{}, err
	} else if !ok {
		return Tokens{}, ErrInvalidCredentials
	}
	if err := s.Store.ResetPinFailures(ctx, user.ID); err != nil {
		return Tokens{}, err
	}
	return s.openSession(ctx, user.ID, "")
}

// CreateLoginChallenge issues a single-use challenge for a device. An
// unknown or revoked device gets the same answer as a real one would
// have gotten wrong later — the failure surfaces at login, not here, so
// device IDs can't be probed.
func (s *Service) CreateLoginChallenge(ctx context.Context, deviceID string) (Challenge, error) {
	b, err := s.Random(32)
	if err != nil {
		return Challenge{}, err
	}
	c := Challenge{ID: s.NewID(), DeviceID: deviceID, Bytes: b, ExpiresAt: s.Now().Add(LoginChallengeTTL)}
	if err := s.Store.CreateChallenge(ctx, c); err != nil {
		return Challenge{}, err
	}
	return c, nil
}

// LoginBiometric authenticates with a device signature over a
// server-issued challenge. The challenge is spent before the signature
// is checked, so a wrong signature burns it: an attacker gets one try
// per challenge, not unlimited tries against one.
func (s *Service) LoginBiometric(ctx context.Context, deviceID, challengeID string, assertion []byte) (Tokens, error) {
	now := s.Now()

	ch, ok, err := s.Store.ConsumeChallenge(ctx, challengeID, deviceID, now)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		return Tokens{}, ErrInvalidCredentials
	}
	dev, found, err := s.Store.GetDevice(ctx, deviceID)
	if err != nil {
		return Tokens{}, err
	}
	if !found || dev.RevokedAt != nil || !verifyDeviceAssertion(dev, ch.Bytes, assertion) {
		return Tokens{}, ErrInvalidCredentials
	}
	user, found, err := s.Store.UserByID(ctx, dev.UserID)
	if err != nil {
		return Tokens{}, err
	}
	if !found {
		return Tokens{}, ErrInvalidCredentials
	}
	if user.Status == StatusFrozen {
		return Tokens{}, ErrAccountFrozen
	}
	if err := s.Store.TouchDevice(ctx, dev.ID, now); err != nil {
		return Tokens{}, err
	}
	return s.openSession(ctx, user.ID, dev.ID)
}

func verifyDeviceAssertion(dev Device, challenge, assertion []byte) bool {
	if dev.Platform == attest.PlatformAndroid {
		key, err := x509.ParsePKIXPublicKey(dev.PublicKey)
		pub, ok := key.(*ecdsa.PublicKey)
		return err == nil && ok && pub.Curve.Params().Name == "P-256" &&
			ecdsa.VerifyASN1(pub, sha256Sum(challenge), assertion)
	}
	return ed25519.Verify(ed25519.PublicKey(dev.PublicKey), challenge, assertion)
}

func sha256Sum(value []byte) []byte {
	sum := sha256.Sum256(value)
	return sum[:]
}

func (s *Service) openSession(ctx context.Context, userID, deviceID string) (Tokens, error) {
	now := s.Now()
	rawRefresh, refreshHash, err := s.newOpaqueToken()
	if err != nil {
		return Tokens{}, err
	}
	sess := Session{ID: s.NewID(), UserID: userID, DeviceID: deviceID}
	if err := s.Store.CreateSession(ctx, sess, RefreshToken{
		ID: s.NewID(), SessionID: sess.ID, TokenHash: refreshHash, ExpiresAt: now.Add(RefreshTokenTTL),
	}); err != nil {
		return Tokens{}, err
	}
	return s.tokens(userID, sess.ID, deviceID, rawRefresh)
}

func (s *Service) tokens(userID, sessionID, deviceID, rawRefresh string) (Tokens, error) {
	access, exp, err := s.Signer.Issue(userID, sessionID, deviceID)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{
		UserID: userID, AccessToken: access, AccessExpiresIn: exp.Sub(s.Now()),
		RefreshToken: rawRefresh, SessionID: sessionID, DeviceID: deviceID,
	}, nil
}

// Refresh rotates a refresh token: the presented token is spent and a
// new one issued. Presenting an already-spent token means either the
// client or an attacker holds a stale copy — there is no way to tell
// which — so the whole session is revoked and both must log in again.
// That reuse detection is what makes stealing a refresh token a
// one-shot, self-revealing act rather than a silent 30-day foothold.
func (s *Service) Refresh(ctx context.Context, rawRefresh string) (Tokens, error) {
	now := s.Now()

	old, found, err := s.Store.GetRefreshToken(ctx, hashToken(rawRefresh))
	if err != nil {
		return Tokens{}, err
	}
	if !found || now.After(old.ExpiresAt) {
		return Tokens{}, ErrUnauthenticated
	}
	sess, found, err := s.Store.GetSession(ctx, old.SessionID)
	if err != nil {
		return Tokens{}, err
	}
	if !found || sess.RevokedAt != nil {
		return Tokens{}, ErrUnauthenticated
	}
	user, found, err := s.Store.UserByID(ctx, sess.UserID)
	if err != nil {
		return Tokens{}, err
	}
	if !found || user.Status == StatusFrozen {
		return Tokens{}, ErrUnauthenticated
	}

	newRaw, newHash, err := s.newOpaqueToken()
	if err != nil {
		return Tokens{}, err
	}
	rotated, err := s.Store.RotateRefreshToken(ctx, old.ID, RefreshToken{
		ID: s.NewID(), SessionID: sess.ID, TokenHash: newHash, ExpiresAt: now.Add(RefreshTokenTTL),
	}, now)
	if err != nil {
		return Tokens{}, err
	}
	if !rotated {
		if err := s.Store.RevokeSession(ctx, sess.ID, now); err != nil {
			return Tokens{}, err
		}
		return Tokens{}, ErrUnauthenticated
	}
	return s.tokens(sess.UserID, sess.ID, sess.DeviceID, newRaw)
}

// Introspect reports whether an access token is currently good:
// correctly signed and unexpired, its session not revoked, its account
// not frozen. This lookup is what lets FreezeAccount bite immediately.
func (s *Service) Introspect(ctx context.Context, access string) (token.Claims, bool, error) {
	claims, err := s.Signer.Verify(access)
	if err != nil {
		return token.Claims{}, false, nil
	}
	sess, found, err := s.Store.GetSession(ctx, claims.SessionID)
	if err != nil {
		return token.Claims{}, false, err
	}
	if !found || sess.RevokedAt != nil || sess.UserID != claims.UserID {
		return token.Claims{}, false, nil
	}
	user, found, err := s.Store.UserByID(ctx, claims.UserID)
	if err != nil {
		return token.Claims{}, false, err
	}
	if !found || user.Status == StatusFrozen {
		return token.Claims{}, false, nil
	}
	return claims, true, nil
}

// RegisterDevice binds an additional device to an authenticated user.
func (s *Service) RegisterDevice(ctx context.Context, userID string, att attest.Attestation, name string) (string, error) {
	pub, err := s.Attest.Verify(att)
	if err != nil {
		return "", ErrInvalidCredentials
	}
	dev, err := s.Store.CreateDevice(ctx, Device{
		ID: s.NewID(), UserID: userID, Platform: att.Platform, DisplayName: name, PublicKey: pub, LastSeenAt: s.Now(),
	})
	if err != nil {
		return "", err
	}
	return dev.ID, nil
}

// ListDevices returns the caller's non-revoked devices.
func (s *Service) ListDevices(ctx context.Context, userID string) ([]Device, error) {
	return s.Store.ListDevices(ctx, userID)
}

// RevokeDevice unbinds one of the caller's devices and ends its sessions.
func (s *Service) RevokeDevice(ctx context.Context, userID, deviceID string) error {
	ok, err := s.Store.RevokeDevice(ctx, userID, deviceID, s.Now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// Freeze immediately locks the account: every session and device is
// revoked in the same transaction, so the next introspection or
// refresh from any device fails.
func (s *Service) Freeze(ctx context.Context, userID string) error {
	return s.Store.FreezeUser(ctx, userID, s.Now())
}

// AdminFreeze freezes an account on a staff member's behalf (the back
// office has already authorised and audited it). ErrNotFound for an
// unknown user; freezing a frozen account changes nothing.
func (s *Service) AdminFreeze(ctx context.Context, userID string) error {
	_, ok, err := s.Store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return s.Store.FreezeUser(ctx, userID, s.Now())
}

// Unfreeze lets a frozen account sign in again, on a staff member's
// behalf after maker-checker approval in the back office. The sessions
// and devices the freeze revoked stay revoked: the customer signs in
// afresh. ErrNotFound for an unknown user; unfreezing an active account
// changes nothing.
func (s *Service) Unfreeze(ctx context.Context, userID string) error {
	ok, err := s.Store.UnfreezeUser(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// AccountSummary is what staff see of an account.
type AccountSummary struct {
	User          User
	ActiveDevices int
}

// Account returns an account's identity and security state for staff.
func (s *Service) Account(ctx context.Context, userID string) (AccountSummary, error) {
	u, ok, err := s.Store.UserByID(ctx, userID)
	if err != nil {
		return AccountSummary{}, err
	}
	if !ok {
		return AccountSummary{}, ErrNotFound
	}
	devs, err := s.Store.ListDevices(ctx, userID)
	if err != nil {
		return AccountSummary{}, err
	}
	return AccountSummary{User: u, ActiveDevices: len(devs)}, nil
}
