package postgres

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/identity-auth/internal/auth"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("IDENTITY_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("IDENTITY_AUTH_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return NewStore(pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables))
}

func newAccount(t *testing.T) auth.NewAccount {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	u := auth.User{ID: uuid.NewString(), Identifier: "+3161" + uuid.NewString()[:8], PinHash: "h", Status: auth.StatusActive}
	sid := uuid.NewString()
	return auth.NewAccount{
		User:    u,
		Device:  auth.Device{ID: uuid.NewString(), Platform: "IOS_APP_ATTEST", DisplayName: "iPhone", PublicKey: pub, LastSeenAt: time.Now()},
		Session: auth.Session{ID: sid},
		Refresh: auth.RefreshToken{ID: uuid.NewString(), SessionID: sid, TokenHash: []byte(uuid.NewString()), ExpiresAt: time.Now().Add(time.Hour)},
	}
}

func TestAccountLifecycleAndFreeze(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	a := newAccount(t)
	if err := s.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	dup := newAccount(t)
	dup.User.Identifier = a.User.Identifier
	if err := s.CreateAccount(ctx, dup); err == nil {
		t.Fatal("duplicate identifier must fail")
	}
	if _, ok, _ := s.UserByID(ctx, dup.User.ID); ok {
		t.Fatal("failed CreateAccount must leave no partial rows")
	}
	if err := s.FreezeUser(ctx, a.User.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	u, _, _ := s.UserByID(ctx, a.User.ID)
	sess, _, _ := s.GetSession(ctx, a.Session.ID)
	devs, _ := s.ListDevices(ctx, a.User.ID)
	if u.Status != auth.StatusFrozen || sess.RevokedAt == nil || len(devs) != 0 {
		t.Fatalf("freeze incomplete: %+v %+v %d", u, sess, len(devs))
	}
	// Unfreeze reactivates the account but leaves what the freeze revoked
	// revoked: the customer signs in afresh.
	if ok, err := s.UnfreezeUser(ctx, a.User.ID); err != nil || !ok {
		t.Fatalf("unfreeze: %v %v", ok, err)
	}
	u, _, _ = s.UserByID(ctx, a.User.ID)
	sess, _, _ = s.GetSession(ctx, a.Session.ID)
	if u.Status != auth.StatusActive || sess.RevokedAt == nil {
		t.Fatalf("unfreeze: %+v %+v", u, sess)
	}
	if ok, err := s.UnfreezeUser(ctx, uuid.NewString()); err != nil || ok {
		t.Fatalf("unknown user: %v %v", ok, err)
	}
}

func TestSecureIdentifiersNeverPersistPlaintext(t *testing.T) {
	store := newTestStore(t)
	pool := store.pool
	// newTestStore returns a runtime-role pool; the vault uses the same pool so
	// this also verifies the pii_subject_keys grants.
	wrapper, err := piivault.NewLocalWrapper("test", bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	secure, err := NewSecureStore(pool, piivault.New(pool, wrapper, 0), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := newAccount(t)
	ctx := context.Background()
	if err := secure.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	u, ok, err := secure.UserByIdentifier(ctx, a.User.Identifier)
	if err != nil || !ok || u.Identifier != a.User.Identifier {
		t.Fatalf("secure lookup: %+v %v %v", u, ok, err)
	}
	var legacy *string
	if err := pool.QueryRow(ctx, `SELECT identifier FROM users WHERE id = $1`, a.User.ID).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	if legacy != nil {
		t.Fatalf("identifier persisted in plaintext: %q", *legacy)
	}
	otpID := uuid.NewString()
	if err := secure.CreateOTPRequest(ctx, auth.OTPRequest{ID: otpID, Identifier: a.User.Identifier, CodeHash: []byte("otp"), ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	preAuthHash := []byte("pre-auth-" + uuid.NewString())
	if err := secure.CreatePreAuth(ctx, auth.PreAuth{TokenHash: preAuthHash, Identifier: a.User.Identifier, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := secure.ShredPII(ctx, a.User.ID, "retention test"); err != nil {
		t.Fatal(err)
	}
	if err := secure.ShredPII(ctx, a.User.ID, "retention retry"); err != nil {
		t.Fatalf("shred must be idempotent: %v", err)
	}
	if _, _, err := secure.UserByID(ctx, a.User.ID); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("user PII remained readable after shred: %v", err)
	}
	if _, _, err := secure.GetOTPRequest(ctx, otpID); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("OTP PII remained readable after shred: %v", err)
	}
	if _, _, err := secure.GetPreAuth(ctx, preAuthHash, time.Now()); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("pre-auth PII remained readable after shred: %v", err)
	}
}

func TestRefreshRotationIsSingleUseUnderRace(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	a := newAccount(t)
	if err := s.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := auth.RefreshToken{ID: uuid.NewString(), SessionID: a.Session.ID, TokenHash: []byte(uuid.NewString()), ExpiresAt: time.Now().Add(time.Hour)}
			ok, err := s.RotateRefreshToken(ctx, a.Refresh.ID, next, time.Now())
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("exactly one rotation must win, got %d", wins)
	}
}

func TestSingleUseSpends(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	now := time.Now()
	h := []byte(uuid.NewString())
	if err := s.CreatePreAuth(ctx, auth.PreAuth{TokenHash: h, Identifier: "x", ExpiresAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	first, _ := s.SpendPreAuth(ctx, h, now)
	second, _ := s.SpendPreAuth(ctx, h, now)
	if !first || second {
		t.Fatalf("pre-auth spend: first=%v second=%v", first, second)
	}
	if _, ok, _ := s.GetPreAuth(ctx, h, now); ok {
		t.Fatal("spent pre-auth must not be retrievable")
	}

	a := newAccount(t)
	_ = s.CreateAccount(ctx, a)
	c := auth.Challenge{ID: uuid.NewString(), DeviceID: a.Device.ID, Bytes: []byte("abc"), ExpiresAt: now.Add(time.Minute)}
	_ = s.CreateChallenge(ctx, c)
	if _, ok, _ := s.ConsumeChallenge(ctx, c.ID, uuid.NewString(), now); ok {
		t.Fatal("challenge must be bound to its device")
	}
	if _, ok, _ := s.ConsumeChallenge(ctx, c.ID, a.Device.ID, now); !ok {
		t.Fatal("first consume must succeed")
	}
	if _, ok, _ := s.ConsumeChallenge(ctx, c.ID, a.Device.ID, now); ok {
		t.Fatal("challenge replay must fail")
	}
}

func TestPinLockoutAndDeviceRevocation(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	a := newAccount(t)
	_ = s.CreateAccount(ctx, a)
	now := time.Now()
	for i := 1; i < 3; i++ {
		if until, err := s.RecordPinFailure(ctx, a.User.ID, 3, time.Minute, now); err != nil || until != nil {
			t.Fatalf("failure %d: until=%v err=%v", i, until, err)
		}
	}
	until, err := s.RecordPinFailure(ctx, a.User.ID, 3, time.Minute, now)
	if err != nil || until == nil {
		t.Fatalf("third failure must lock: %v %v", until, err)
	}
	_ = s.ResetPinFailures(ctx, a.User.ID)
	if u, _, _ := s.UserByID(ctx, a.User.ID); u.LockedUntil != nil {
		t.Fatal("reset must clear the lock")
	}

	if ok, _ := s.RevokeDevice(ctx, uuid.NewString(), a.Device.ID, now); ok {
		t.Fatal("another user must not revoke this device")
	}
	if ok, _ := s.RevokeDevice(ctx, a.User.ID, a.Device.ID, now); !ok {
		t.Fatal("owner revoke must succeed")
	}
	if sess, _, _ := s.GetSession(ctx, a.Session.ID); sess.RevokedAt == nil {
		t.Fatal("revoking a device must revoke its sessions")
	}
	if _, err := s.CreateDevice(ctx, auth.Device{ID: uuid.NewString(), UserID: a.User.ID, PublicKey: a.Device.PublicKey, LastSeenAt: now}); err == nil {
		t.Fatal("a public key may be bound only once")
	}
}

func TestResetPinReplacesHashAndRevokesEverySessionAtomically(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	a := newAccount(t)
	if err := s.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	second := auth.Session{ID: uuid.NewString(), UserID: a.User.ID}
	if err := s.CreateSession(ctx, second, auth.RefreshToken{ID: uuid.NewString(), SessionID: second.ID, TokenHash: []byte(uuid.NewString()), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for range 3 {
		_, _ = s.RecordPinFailure(ctx, a.User.ID, 3, time.Minute, now)
	}
	if err := s.ResetPin(ctx, a.User.ID, "new-hash", now); err != nil {
		t.Fatal(err)
	}
	u, _, _ := s.UserByID(ctx, a.User.ID)
	if u.PinHash != "new-hash" || u.LockedUntil != nil {
		t.Fatalf("reset must set the hash and clear the lock: %+v", u)
	}
	for _, id := range []string{a.Session.ID, second.ID} {
		if sess, _, _ := s.GetSession(ctx, id); sess.RevokedAt == nil {
			t.Fatalf("session %s must be revoked", id)
		}
	}
	if devs, _ := s.ListDevices(ctx, a.User.ID); len(devs) != 1 {
		t.Fatal("a passcode reset must not unbind the user's devices")
	}
}

func TestUpdatePinHashKeepsOnlyTheCallersSession(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	a := newAccount(t)
	if err := s.CreateAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	other := auth.Session{ID: uuid.NewString(), UserID: a.User.ID}
	if err := s.CreateSession(ctx, other, auth.RefreshToken{ID: uuid.NewString(), SessionID: other.ID, TokenHash: []byte(uuid.NewString()), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_, _ = s.RecordPinFailure(ctx, a.User.ID, 5, time.Minute, now)
	if u, _, _ := s.UserByID(ctx, a.User.ID); u.PinFailures != 1 {
		t.Fatalf("PinFailures = %d, want 1", u.PinFailures)
	}
	if err := s.UpdatePinHash(ctx, a.User.ID, "new-hash", a.Session.ID, now); err != nil {
		t.Fatal(err)
	}
	u, _, _ := s.UserByID(ctx, a.User.ID)
	if u.PinHash != "new-hash" || u.PinFailures != 0 || u.LockedUntil != nil {
		t.Fatalf("hash must change and failures clear: %+v", u)
	}
	if sess, _, _ := s.GetSession(ctx, a.Session.ID); sess.RevokedAt != nil {
		t.Fatal("the caller's session must survive")
	}
	if sess, _, _ := s.GetSession(ctx, other.ID); sess.RevokedAt == nil {
		t.Fatal("the other session must be revoked")
	}
}

func TestADeviceKeyBelongsToOneAccount(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	first := newAccount(t)
	if used, err := s.DeviceKeyInUse(ctx, first.Device.PublicKey); err != nil || used {
		t.Fatalf("DeviceKeyInUse(new key) = %v, %v, want false", used, err)
	}
	if err := s.CreateAccount(ctx, first); err != nil {
		t.Fatal(err)
	}
	if used, err := s.DeviceKeyInUse(ctx, first.Device.PublicKey); err != nil || !used {
		t.Fatalf("DeviceKeyInUse(bound key) = %v, %v, want true", used, err)
	}

	second := newAccount(t)
	second.Device.PublicKey = first.Device.PublicKey
	if err := s.CreateAccount(ctx, second); !errors.Is(err, auth.ErrDeviceAlreadyRegistered) {
		t.Fatalf("CreateAccount(same key) = %v, want ErrDeviceAlreadyRegistered", err)
	}
	if _, ok, _ := s.UserByID(ctx, second.User.ID); ok {
		t.Fatal("a refused sign-up must leave no user behind")
	}
}
