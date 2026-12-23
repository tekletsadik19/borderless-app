// Package auth is the identity domain: onboarding by one-time code,
// PIN and device-bound biometric login, rotating refresh tokens, and
// account freezing. It depends only on the Store interface and small
// injected collaborators, so every rule here is unit-tested without a
// database.
package auth

import (
	"context"
	"errors"
	"time"
)

// Policy constants. Each is a security decision, not a tuning knob.
const (
	OTPTTL            = 5 * time.Minute
	OTPMaxAttempts    = 5 // wrong guesses before the code is burned
	ResendCooldown    = 60 * time.Second
	PreAuthTTL        = 10 * time.Minute
	MaxPinAttempts    = 5
	PinLockDuration   = 15 * time.Minute
	RefreshTokenTTL   = 30 * 24 * time.Hour
	LoginChallengeTTL = 2 * time.Minute
)

// User statuses.
const (
	StatusActive = "ACTIVE"
	StatusFrozen = "FROZEN"
)

// The error set is intentionally small and coarse: distinguishing
// "wrong code" from "expired code" from "no such request" would let an
// attacker learn which guesses are getting warm.
var (
	// ErrInvalidCredentials covers every failed authentication step
	// (bad or expired OTP, unknown/used pre-auth token, wrong PIN,
	// bad assertion, unknown refresh token).
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	// ErrLocked is returned when PIN login is temporarily blocked by
	// too many failed attempts.
	ErrLocked = errors.New("auth: temporarily locked")
	// ErrTooManyRequests is returned when a one-time code is requested
	// again before the cooldown has elapsed.
	ErrTooManyRequests = errors.New("auth: too many requests")
	// ErrAccountFrozen is returned to a caller who has authenticated
	// successfully but whose account is frozen.
	ErrAccountFrozen = errors.New("auth: account frozen")
	// ErrUnauthenticated covers a missing, invalid, expired or revoked
	// access token or refresh token.
	ErrUnauthenticated = errors.New("auth: unauthenticated")
	// ErrNotFound is returned when the caller references one of their
	// own resources (a device) that does not exist.
	ErrNotFound = errors.New("auth: not found")
	// ErrDeviceAlreadyRegistered is returned at sign-up when this device's
	// key is already bound to an account. A device belongs to one account;
	// it is never silently moved to another.
	ErrDeviceAlreadyRegistered = errors.New("auth: device already registered")
	// ErrUnsupported is returned when an optional sign-in method (Sign in
	// with Apple) is not configured on this deployment.
	ErrUnsupported = errors.New("auth: not supported")
)

// User is an account.
type User struct {
	ID          string
	Identifier  string
	PinHash     string
	Language    int32
	Status      string
	LockedUntil *time.Time
	// PinFailures is the count of consecutive wrong PINs since the last
	// success or lock (the counter restarts when a lock is applied).
	PinFailures int
}

// OTPRequest is an issued one-time code (stored only as a keyed hash).
type OTPRequest struct {
	ID         string
	Identifier string
	CodeHash   []byte
	ExpiresAt  time.Time
	Attempts   int
	Consumed   bool
	CreatedAt  time.Time
}

// PreAuth proves the OTP step was completed; SetPin or Login spends it.
type PreAuth struct {
	TokenHash  []byte
	Identifier string
	IsNewUser  bool
	ExpiresAt  time.Time
}

// Device is a bound device and the public key it proved it holds.
type Device struct {
	ID          string
	UserID      string
	Platform    string
	DisplayName string
	// PublicKey is the encoded platform key: raw Ed25519 for iOS and DER
	// SubjectPublicKeyInfo P-256 for Android. Platform selects verification.
	PublicKey  []byte
	LastSeenAt time.Time
	RevokedAt  *time.Time
}

// Session is one login. Refresh tokens belong to a session, and
// revoking the session invalidates every token descended from it.
type Session struct {
	ID        string
	UserID    string
	DeviceID  string // empty for PIN-only sessions
	RevokedAt *time.Time
}

// RefreshToken is one link in a session's rotation chain (stored only
// as a hash).
type RefreshToken struct {
	ID        string
	SessionID string
	TokenHash []byte
	ExpiresAt time.Time
	RotatedAt *time.Time
}

// Challenge is a single-use random value a device signs to log in.
type Challenge struct {
	ID        string
	DeviceID  string
	Bytes     []byte
	ExpiresAt time.Time
}

// NewAccount is everything SetPin creates, persisted atomically so a
// half-created account (user without a session, session without a
// device) can never exist.
type NewAccount struct {
	User    User
	Device  Device
	Session Session
	Refresh RefreshToken
}

// Tokens is the result of any successful authentication.
type Tokens struct {
	UserID          string
	AccessToken     string
	AccessExpiresIn time.Duration
	RefreshToken    string
	SessionID       string
	DeviceID        string
}

// Store is the persistence boundary. Every method that guards a
// security invariant (single use, attempt counting, rotation) is a
// single atomic operation on the store's side, never a read followed
// by a write in the domain layer — that pattern is a race.
type Store interface {
	LatestOTPRequest(ctx context.Context, identifier string) (OTPRequest, bool, error)
	CreateOTPRequest(ctx context.Context, r OTPRequest) error
	GetOTPRequest(ctx context.Context, id string) (OTPRequest, bool, error)
	// RecordOTPFailure increments the attempt counter and returns it.
	RecordOTPFailure(ctx context.Context, id string) (int, error)
	// ConsumeOTPRequest marks the request used, returning false if it
	// was already used or has expired.
	ConsumeOTPRequest(ctx context.Context, id string, now time.Time) (bool, error)

	CreatePreAuth(ctx context.Context, p PreAuth) error
	// GetPreAuth returns an unexpired, unspent pre-auth token.
	GetPreAuth(ctx context.Context, tokenHash []byte, now time.Time) (PreAuth, bool, error)
	// SpendPreAuth marks it spent, returning false if it already was.
	SpendPreAuth(ctx context.Context, tokenHash []byte, now time.Time) (bool, error)

	UserByIdentifier(ctx context.Context, identifier string) (User, bool, error)
	UserByID(ctx context.Context, id string) (User, bool, error)
	// CreateAccount persists user, device, session and first refresh
	// token in one transaction. Fails if the identifier is taken, or with
	// ErrDeviceAlreadyRegistered if the device key is bound to an account.
	CreateAccount(ctx context.Context, a NewAccount) error
	// DeviceKeyInUse reports whether a device with this public key exists.
	DeviceKeyInUse(ctx context.Context, publicKey []byte) (bool, error)
	// RecordPinFailure atomically increments the failure counter and,
	// on reaching max, sets the lock. Returns the new locked-until (nil
	// if not locked).
	RecordPinFailure(ctx context.Context, userID string, max int, lockFor time.Duration, now time.Time) (*time.Time, error)
	ResetPinFailures(ctx context.Context, userID string) error
	// ResetPin atomically replaces the PIN hash, clears any failure count
	// and lockout, and revokes every session the user has.
	ResetPin(ctx context.Context, userID, pinHash string, now time.Time) error
	// UpdatePinHash replaces the PIN hash for a signed-in change, clears
	// the failure count, and revokes every session except keepSessionID.
	UpdatePinHash(ctx context.Context, userID, pinHash, keepSessionID string, now time.Time) error

	CreateSession(ctx context.Context, s Session, first RefreshToken) error
	GetSession(ctx context.Context, id string) (Session, bool, error)
	RevokeSession(ctx context.Context, id string, now time.Time) error
	GetRefreshToken(ctx context.Context, tokenHash []byte) (RefreshToken, bool, error)
	// RotateRefreshToken atomically marks old rotated and inserts next.
	// Returns false if old was already rotated (a reuse attempt).
	RotateRefreshToken(ctx context.Context, oldID string, next RefreshToken, now time.Time) (bool, error)

	CreateDevice(ctx context.Context, d Device) (Device, error)
	GetDevice(ctx context.Context, id string) (Device, bool, error)
	ListDevices(ctx context.Context, userID string) ([]Device, error)
	// RevokeDevice revokes the device and every session bound to it.
	RevokeDevice(ctx context.Context, userID, deviceID string, now time.Time) (bool, error)
	TouchDevice(ctx context.Context, id string, now time.Time) error

	CreateChallenge(ctx context.Context, c Challenge) error
	// ConsumeChallenge atomically spends an unexpired challenge issued
	// for the given device, returning false otherwise.
	ConsumeChallenge(ctx context.Context, id, deviceID string, now time.Time) (Challenge, bool, error)

	// FreezeUser sets the user FROZEN and revokes every session and
	// device, in one transaction.
	FreezeUser(ctx context.Context, userID string, now time.Time) error
	// UnfreezeUser sets a FROZEN user ACTIVE again, reporting whether the
	// user exists. Revoked sessions and devices stay revoked.
	UnfreezeUser(ctx context.Context, userID string) (bool, error)
}
