package postgres

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/notifications/internal/notify"
	"github.com/borderless/backend/services/notifications/internal/provider"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("NOTIFICATIONS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NOTIFICATIONS_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
}

func testStore(t *testing.T) *Store {
	t.Helper()
	pool := testPool(t)
	wrapper, err := piivault.NewLocalWrapper("test", bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewSecureStore(pool, piivault.New(pool, wrapper, 0), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// The whole path against Postgres as the restricted runtime role: a device,
// a language, a send, a repeat that sends nothing, quiet hours, a dead token.
func TestService_EndToEndOnPostgres(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	now := time.Now().UTC()
	svc := &notify.Service{Store: store, Provider: provider.Simulated{}, Now: func() time.Time { return now }}
	user := "user-" + uuid.NewString()
	params := map[string]string{"recipient": "Tigist"}

	if st, _, _ := svc.Notify(ctx, "ev-"+user, user, notify.TransferCompleted, params); st != notify.NoDevice {
		t.Fatalf("no device yet: %s", st)
	}
	if err := store.AddDevice(ctx, notify.Device{UserID: user, Platform: notify.IOS, Token: "tok-" + user}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPreferences(ctx, user, notify.Preferences{Locale: notify.Tigrinya, PushEnabled: true, QuietStart: -1, QuietEnd: -1}); err != nil {
		t.Fatal(err)
	}
	ev := "ev2-" + user
	if st, dup, err := svc.Notify(ctx, ev, user, notify.TransferCompleted, params); err != nil || st != notify.Sent || dup {
		t.Fatalf("%s %v %v", st, dup, err)
	}
	var legacyParams *string
	var paramsCiphertext []byte
	if err := store.Pool.QueryRow(ctx, `SELECT params::text, params_ciphertext FROM deliveries WHERE event_id = $1 AND user_id = $2`, ev, user).Scan(&legacyParams, &paramsCiphertext); err != nil {
		t.Fatal(err)
	}
	if legacyParams != nil || len(paramsCiphertext) == 0 {
		t.Fatalf("delivery params storage plaintext=%v ciphertext=%d", legacyParams, len(paramsCiphertext))
	}
	if st, dup, _ := svc.Notify(ctx, ev, user, notify.TransferCompleted, params); st != notify.Sent || !dup {
		t.Fatalf("repeat: %s dup=%v", st, dup)
	}

	// a token that moves to another person leaves the first
	other := "user-" + uuid.NewString()
	if err := store.AddDevice(ctx, notify.Device{UserID: other, Platform: notify.IOS, Token: "tok-" + user}); err != nil {
		t.Fatal(err)
	}
	if d, _ := store.Devices(ctx, user); len(d) != 0 {
		t.Fatalf("the first person still has the token: %v", d)
	}
	if d, _ := store.Devices(ctx, other); len(d) != 1 {
		t.Fatalf("the second person's devices: %v", d)
	}

	// a dead token is dropped on the first send
	if err := store.AddDevice(ctx, notify.Device{UserID: user, Platform: notify.IOS, Token: "dead-" + user}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := svc.Notify(ctx, "ev3-"+user, user, notify.TransferFailed, params); st != notify.NoDevice {
		t.Fatalf("dead token: %s", st)
	}
	if d, _ := store.Devices(ctx, user); len(d) != 0 {
		t.Fatalf("dead token kept: %v", d)
	}

	// quiet hours: deferred, then sent by the dispatcher once they end
	if err := store.AddDevice(ctx, notify.Device{UserID: user, Platform: notify.IOS, Token: "tok2-" + user}); err != nil {
		t.Fatal(err)
	}
	local := now.Hour()*60 + now.Minute()
	if err := store.SetPreferences(ctx, user, notify.Preferences{Locale: notify.English, PushEnabled: true, QuietStart: (local + 1430) % 1440, QuietEnd: (local + 60) % 1440}); err != nil {
		t.Fatal(err)
	}
	ev4 := "ev4-" + user
	if st, _, _ := svc.Notify(ctx, ev4, user, notify.TransferCompleted, params); st != notify.Deferred {
		t.Fatalf("quiet hours: %s", st)
	}
	svc.Now = func() time.Time { return now.Add(2 * time.Hour) }
	if n, err := svc.SendDue(ctx, 1000); err != nil || n < 1 {
		t.Fatalf("SendDue = %d %v", n, err)
	}
	var status string
	if err := store.Pool.QueryRow(ctx, `SELECT status FROM deliveries WHERE event_id = $1 AND user_id = $2`, ev4, user).Scan(&status); err != nil || status != "SENT" {
		t.Fatalf("deferred delivery status = %q %v", status, err)
	}
}

func TestSecurityAlertGoesDuringQuietHoursAndWithPushOff(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	svc := &notify.Service{Store: store, Provider: provider.Simulated{}, Now: time.Now}
	user := "user-" + uuid.NewString()
	_ = store.AddDevice(ctx, notify.Device{UserID: user, Platform: notify.IOS, Token: "tok-" + user})
	_ = store.SetPreferences(ctx, user, notify.Preferences{Locale: notify.Oromo, PushEnabled: false, QuietStart: -1, QuietEnd: -1})
	if st, _, _ := svc.Notify(ctx, "sec-"+user, user, notify.SecurityNewDevice, nil); st != notify.Sent {
		t.Fatalf("security with push off: %s", st)
	}
}

func TestDeviceTokensAreEncryptedAndShredded(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	user := "privacy-" + uuid.NewString()
	token := "secret-token-" + user
	if err := store.AddDevice(ctx, notify.Device{UserID: user, Platform: notify.IOS, Token: token}); err != nil {
		t.Fatal(err)
	}
	var plaintext *string
	var ciphertext []byte
	if err := store.Pool.QueryRow(ctx, `SELECT token, token_ciphertext FROM devices WHERE user_id = $1`, user).Scan(&plaintext, &ciphertext); err != nil {
		t.Fatal(err)
	}
	if plaintext != nil || len(ciphertext) == 0 {
		t.Fatalf("token storage plaintext=%v ciphertext=%d", plaintext, len(ciphertext))
	}
	if err := store.ShredPII(ctx, user, "retention test"); err != nil {
		t.Fatal(err)
	}
	if err := store.ShredPII(ctx, user, "retention retry"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Devices(ctx, user); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("shredded token remained readable: %v", err)
	}
}

func TestBackfillDeviceTokensIsExplicitAndIdempotent(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	user := "backfill-" + uuid.NewString()
	token := "legacy-token-" + user
	id := uuid.NewString()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO devices (id, user_id, platform, token) VALUES ($1, $2, 'IOS', $3)`, id, user, token); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `
		INSERT INTO deliveries (event_id, user_id, kind, params, status) VALUES ($1, $2, 'TRANSFER_COMPLETED', '{"recipient":"Legacy"}', 'SENT')`, "legacy-"+user, user); err != nil {
		t.Fatal(err)
	}
	if err := store.BackfillPII(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.BackfillPII(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.VerifyPII(ctx); err != nil {
		t.Fatal(err)
	}
	var legacyParams *string
	var paramsCiphertext []byte
	if err := store.Pool.QueryRow(ctx, `SELECT params::text, params_ciphertext FROM deliveries WHERE event_id = $1`, "legacy-"+user).Scan(&legacyParams, &paramsCiphertext); err != nil {
		t.Fatal(err)
	}
	if legacyParams != nil || len(paramsCiphertext) == 0 {
		t.Fatalf("backfilled delivery params plaintext=%v ciphertext=%d", legacyParams, len(paramsCiphertext))
	}
	devices, err := store.Devices(ctx, user)
	if err != nil || len(devices) != 1 || devices[0].Token != token {
		t.Fatalf("backfilled device = %#v, err=%v", devices, err)
	}
}
