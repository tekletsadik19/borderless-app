package piivault

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/google/uuid"
	"github.com/googleapis/gax-go/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func localWrapper(t *testing.T) *LocalWrapper {
	t.Helper()
	w, err := NewLocalWrapper("local-test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// newVault uses a throwaway database on the Postgres at
// PIIVAULT_TEST_DATABASE_URL (a login that may create databases).
// Skipped when unset.
func newVault(t *testing.T, ttl time.Duration) (*Vault, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("PIIVAULT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PIIVAULT_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "piivault_it_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
	})
	if _, err := pool.Exec(ctx, Schema); err != nil {
		t.Fatal(err)
	}
	return New(pool, localWrapper(t), ttl), pool
}

func TestLocalWrapper_RoundTripAndTamper(t *testing.T) {
	w := localWrapper(t)
	dek := bytes.Repeat([]byte{1}, 32)
	wrapped, err := w.Wrap(context.Background(), dek)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.Unwrap(context.Background(), wrapped)
	if err != nil || !bytes.Equal(got, dek) {
		t.Fatalf("unwrap = %x, %v", got, err)
	}
	wrapped[len(wrapped)-1] ^= 1
	if _, err := w.Unwrap(context.Background(), wrapped); err == nil {
		t.Fatal("tampered wrapped key accepted")
	}
	if _, err := NewLocalWrapper("x", []byte("short")); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestBlindIndex_DeterministicKeyedAndPurposeBound(t *testing.T) {
	k1, k2 := []byte("index-key-1"), []byte("index-key-2")
	a := BlindIndex(k1, "recipient.account", "911223344")
	if a != BlindIndex(k1, "recipient.account", "911223344") {
		t.Fatal("not deterministic")
	}
	if a == BlindIndex(k2, "recipient.account", "911223344") {
		t.Fatal("not keyed")
	}
	if a == BlindIndex(k1, "user.phone", "911223344") {
		t.Fatal("same digest across purposes")
	}
}

func TestVault_SealOpenIsBoundToSubjectAndField(t *testing.T) {
	v, _ := newVault(t, time.Minute)
	ctx := context.Background()
	sealed, err := v.Seal(ctx, "user-1", "name", []byte("Tigist Alemu"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("Tigist")) {
		t.Fatal("plaintext visible in ciphertext")
	}
	got, err := v.Open(ctx, "user-1", "name", sealed)
	if err != nil || string(got) != "Tigist Alemu" {
		t.Fatalf("open = %q, %v", got, err)
	}
	if _, err := v.Seal(ctx, "user-2", "name", []byte("someone")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ subject, field string }{{"user-2", "name"}, {"user-1", "phone"}} {
		if _, err := v.Open(ctx, c.subject, c.field, sealed); !errors.Is(err, ErrCiphertext) {
			t.Errorf("moved to %s/%s: %v", c.subject, c.field, err)
		}
	}
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 1
	if _, err := v.Open(ctx, "user-1", "name", tampered); !errors.Is(err, ErrCiphertext) {
		t.Fatalf("tampered: %v", err)
	}
	if _, err := v.Seal(ctx, "user-1", "Bad Field", nil); err == nil {
		t.Fatal("invalid field name accepted")
	}
}

func TestVault_ShredMakesDataUnreadableForever(t *testing.T) {
	v, pool := newVault(t, time.Hour) // a long cache must not outlive a shred in this process
	ctx := context.Background()
	sealed, err := v.Seal(ctx, "user-1", "name", []byte("Tigist Alemu"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Open(ctx, "user-1", "name", sealed); err != nil {
		t.Fatal(err)
	}
	if err := v.Shred(ctx, "user-1", "GDPR erasure request 2026-12-04"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Open(ctx, "user-1", "name", sealed); !errors.Is(err, ErrShredded) {
		t.Fatalf("open after shred: %v", err)
	}
	if _, err := v.Seal(ctx, "user-1", "name", []byte("new")); !errors.Is(err, ErrShredded) {
		t.Fatalf("seal after shred: %v", err)
	}
	// A fresh vault (another replica) can't read it either.
	other := New(pool, localWrapper(t), time.Hour)
	if _, err := other.Open(ctx, "user-1", "name", sealed); !errors.Is(err, ErrShredded) {
		t.Fatalf("other replica after shred: %v", err)
	}
	if err := v.Shred(ctx, "user-1", "again"); err != nil {
		t.Fatalf("second shred: %v", err)
	}
	if err := v.Shred(ctx, "never-seen", "erased before any data"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Seal(ctx, "never-seen", "name", []byte("x")); !errors.Is(err, ErrShredded) {
		t.Fatalf("a pre-shredded subject got a key: %v", err)
	}
	if err := v.Shred(ctx, "user-2", ""); err == nil {
		t.Fatal("shred without a reason accepted")
	}
}

func TestVault_ConcurrentFirstUseCreatesOneKey(t *testing.T) {
	v, pool := newVault(t, 0)
	ctx := context.Background()
	var wg sync.WaitGroup
	sealed := make([][]byte, 8)
	for i := range sealed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := v.Seal(ctx, "user-race", "name", []byte("x"))
			if err != nil {
				t.Error(err)
			}
			sealed[i] = s
		}()
	}
	wg.Wait()
	for i, s := range sealed {
		if _, err := v.Open(ctx, "user-race", "name", s); err != nil {
			t.Fatalf("ciphertext %d unreadable: a racing writer used a key that was not stored (%v)", i, err)
		}
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM pii_subject_keys WHERE subject_id = 'user-race'`).Scan(&n)
	if n != 1 {
		t.Fatalf("keys = %d", n)
	}
}

func TestSchema_OnlyShreddingIsAllowed(t *testing.T) {
	v, pool := newVault(t, 0)
	ctx := context.Background()
	if _, err := v.Seal(ctx, "user-1", "name", []byte("x")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE pii_subject_keys SET wrapped_dek = '\x00' WHERE subject_id = 'user-1'`,
		`DELETE FROM pii_subject_keys WHERE subject_id = 'user-1'`,
	} {
		if _, err := pool.Exec(ctx, q); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
	if err := v.Shred(ctx, "user-1", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE pii_subject_keys SET shred_reason = 'changed' WHERE subject_id = 'user-1'`); err == nil {
		t.Fatal("a shredded row was changed")
	}
}

type fakeKMS struct {
	lw       *LocalWrapper
	corrupt  bool
	lastName string
}

func (f *fakeKMS) Encrypt(ctx context.Context, req *kmspb.EncryptRequest, _ ...gax.CallOption) (*kmspb.EncryptResponse, error) {
	f.lastName = req.GetName()
	if req.GetPlaintextCrc32C().GetValue() != crc(req.GetPlaintext()) || !bytes.Equal(req.GetAdditionalAuthenticatedData(), kmsAAD) {
		return nil, errors.New("bad request")
	}
	ct, err := f.lw.Wrap(ctx, req.GetPlaintext())
	if err != nil {
		return nil, err
	}
	sum := crc(ct)
	if f.corrupt {
		sum++
	}
	return &kmspb.EncryptResponse{Ciphertext: ct, CiphertextCrc32C: wrapperspb.Int64(sum),
		VerifiedPlaintextCrc32C: true, VerifiedAdditionalAuthenticatedDataCrc32C: true}, nil
}

func (f *fakeKMS) Decrypt(ctx context.Context, req *kmspb.DecryptRequest, _ ...gax.CallOption) (*kmspb.DecryptResponse, error) {
	pt, err := f.lw.Unwrap(ctx, req.GetCiphertext())
	if err != nil {
		return nil, err
	}
	return &kmspb.DecryptResponse{Plaintext: pt, PlaintextCrc32C: wrapperspb.Int64(crc(pt))}, nil
}

func TestKMSWrapper_RoundTripAndIntegrityChecks(t *testing.T) {
	f := &fakeKMS{lw: localWrapper(t)}
	w := &KMSWrapper{Client: f, KeyName: "projects/p/locations/europe-west3/keyRings/r/cryptoKeys/pii"}
	dek := bytes.Repeat([]byte{9}, 32)
	wrapped, err := w.Wrap(context.Background(), dek)
	if err != nil || f.lastName != w.KeyName {
		t.Fatalf("wrap: %v (key %q)", err, f.lastName)
	}
	got, err := w.Unwrap(context.Background(), wrapped)
	if err != nil || !bytes.Equal(got, dek) {
		t.Fatalf("unwrap: %x, %v", got, err)
	}
	f.corrupt = true
	if _, err := w.Wrap(context.Background(), dek); err == nil {
		t.Fatal("a response failing its CRC32C was accepted")
	}
}

func TestNewKMSWrapperRequiresKeyName(t *testing.T) {
	if _, err := NewKMSWrapper(context.Background(), ""); err == nil {
		t.Fatal("expected empty KMS key name to be rejected before client creation")
	}
}
