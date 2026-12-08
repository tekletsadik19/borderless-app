// Integration tests against a real Postgres. Skipped unless
// RECIPIENTS_TEST_DATABASE_URL is set.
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
	"github.com/borderless/backend/services/recipients/internal/recipients"
)

func testPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("RECIPIENTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("RECIPIENTS_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	owner, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	if err := Migrate(owner); err != nil {
		t.Fatal(err)
	}
	return owner, pgaccesstest.AsRuntimeRole(t, owner, dsn, MutableTables)
}

func rec(user string) recipients.Recipient {
	return recipients.Recipient{
		ID: uuid.NewString(), UserID: user, Rail: recipients.RailTelebirr, AccountRef: "911223344",
		DisplayName: "Mom", ResolvedName: "Tigist Alemu", CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
}

func TestRepository_Lifecycle(t *testing.T) {
	_, pool := testPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	user := "user-" + uuid.NewString()

	a := rec(user)
	if err := repo.Insert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := repo.Insert(ctx, rec(user)); !errors.Is(err, recipients.ErrDuplicate) {
		t.Fatalf("duplicate insert: %v", err)
	}

	got, err := repo.Rename(ctx, user, a.ID, "Mother")
	if err != nil || got.DisplayName != "Mother" || got.ResolvedName != "Tigist Alemu" {
		t.Fatalf("rename: %+v, %v", got, err)
	}
	if _, err := repo.Rename(ctx, "someone-else", a.ID, "Mine"); !errors.Is(err, recipients.ErrNotFound) {
		t.Fatalf("cross-user rename: %v", err)
	}
	if _, err := repo.Get(ctx, user, "not-a-uuid"); !errors.Is(err, recipients.ErrNotFound) {
		t.Fatalf("malformed id: %v", err)
	}

	if err := repo.Remove(ctx, user, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Remove(ctx, user, a.ID); !errors.Is(err, recipients.ErrNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	if n, _ := repo.CountActive(ctx, user); n != 0 {
		t.Fatalf("active after remove = %d", n)
	}
	// Removed accounts can be saved again.
	if err := repo.Insert(ctx, rec(user)); err != nil {
		t.Fatalf("re-add after remove: %v", err)
	}
	list, err := repo.List(ctx, user)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestSecureRepositoryNeverPersistsPlaintext(t *testing.T) {
	_, pool := testPool(t)
	wrapper, err := piivault.NewLocalWrapper("test", bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewSecureRepository(pool, piivault.New(pool, wrapper, 0), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a := rec("user-" + uuid.NewString())
	if err := repo.Insert(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, a.UserID, a.ID)
	if err != nil || got.AccountRef != a.AccountRef || got.DisplayName != a.DisplayName {
		t.Fatalf("secure lookup: %+v, %v", got, err)
	}
	var account, display *string
	if err := pool.QueryRow(ctx, `SELECT account_reference, display_name FROM recipients WHERE id = $1`, a.ID).Scan(&account, &display); err != nil {
		t.Fatal(err)
	}
	if account != nil || display != nil {
		t.Fatalf("recipient PII persisted in plaintext: account=%v display=%v", account, display)
	}
	if err := repo.ShredPII(ctx, a.UserID, "retention test"); err != nil {
		t.Fatal(err)
	}
	if err := repo.ShredPII(ctx, a.UserID, "retention retry"); err != nil {
		t.Fatalf("shred must be idempotent: %v", err)
	}
	if _, err := repo.Get(ctx, a.UserID, a.ID); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("recipient PII remained readable after shred: %v", err)
	}
}

func TestRecipients_AccountAndConfirmedNameAreImmutable(t *testing.T) {
	owner, _ := testPool(t)
	ctx := context.Background()
	a := rec("user-" + uuid.NewString())
	if err := NewRepository(owner).Insert(ctx, a); err != nil {
		t.Fatal(err)
	}
	// Even the schema owner cannot rewrite who a recipient is, or delete one.
	for _, q := range []string{
		`UPDATE recipients SET account_reference = '922222222' WHERE id = $1`,
		`UPDATE recipients SET resolved_name = 'Someone Else' WHERE id = $1`,
		`DELETE FROM recipients WHERE id = $1`,
	} {
		if _, err := owner.Exec(ctx, q, a.ID); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
}
