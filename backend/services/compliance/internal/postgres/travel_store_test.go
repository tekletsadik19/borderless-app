package postgres

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

type fixedIdentity struct{ id kyc.PayerIdentity }

func (f fixedIdentity) PayerIdentity(context.Context, string) (kyc.PayerIdentity, error) {
	return f.id, nil
}

func testVault(t *testing.T) *piivault.Vault {
	t.Helper()
	w, err := piivault.NewLocalWrapper("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return piivault.New(testPool(t), w, 0)
}

func TestTravel_RecordSealedImmutableAndErasable(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	vault := testVault(t)
	svc := &travel.Service{
		Store:  NewTravelStore(pool),
		Sealer: vault,
		Identities: fixedIdentity{kyc.PayerIdentity{
			Name: "Selam Tesfaye", DateOfBirth: "1990-04-02", CountryCode: "NL", Verified: true,
		}},
	}
	user, transfer := "user-"+uuid.NewString(), "transfer-"+uuid.NewString()
	payee := travel.Payee{Name: "Almaz Tadesse", Account: "telebirr:911000000"}

	rec, err := svc.Make(ctx, transfer, user, 150_000, "EUR", payee)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Band != tfr.BandAtOrAboveThreshold || rec.Info.PayerName != "Selam Tesfaye" || rec.Info.PayeeAccount != "telebirr:911000000" || rec.Info.PayerDateOfBirth != "1990-04-02" {
		t.Fatalf("record = %+v", rec)
	}

	// Personal data is ciphertext at rest: nowhere in the row in the clear.
	var raw []byte
	var customer, account string
	if err := pool.QueryRow(ctx, `SELECT sealed, payer_customer_id, payer_account FROM transfer_information WHERE transfer_id = $1`, transfer).Scan(&raw, &customer, &account); err != nil {
		t.Fatal(err)
	}
	for _, pii := range []string{"Selam", "Tesfaye", "Almaz", "1990-04-02", "911000000"} {
		if bytes.Contains(raw, []byte(pii)) {
			t.Errorf("%q is in the stored ciphertext in the clear", pii)
		}
	}
	if customer != user || account != "wallet:"+user {
		t.Errorf("clear columns = %q, %q", customer, account)
	}

	// Immutable: the database refuses changes, whatever the role.
	for _, q := range []string{
		`UPDATE transfer_information SET band = 'BELOW_THRESHOLD' WHERE transfer_id = $1`,
		`DELETE FROM transfer_information WHERE transfer_id = $1`,
	} {
		if _, err := pool.Exec(ctx, q, transfer); err == nil {
			t.Errorf("%s was allowed", q)
		}
	}
	if _, err := pool.Exec(ctx, `TRUNCATE transfer_information`); err == nil {
		t.Error("TRUNCATE was allowed")
	}

	// A second record for the same transfer is ignored: the first stands.
	svc.Identities = fixedIdentity{kyc.PayerIdentity{Name: "Other Person", DateOfBirth: "1980-01-01", CountryCode: "DE", Verified: true}}
	again, err := svc.Make(ctx, transfer, user, 5, "EUR", travel.Payee{Name: "Someone Else", Account: "mpesa:1"})
	if err != nil || again.Info != rec.Info || again.Band != rec.Band {
		t.Fatalf("second record = %+v, %v; want the first unchanged", again, err)
	}

	// Erasing the payer makes the personal data unreadable; the skeleton stays.
	if err := vault.Shred(ctx, user, "erasure request"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, transfer); !errors.Is(err, travel.ErrUnreadable) {
		t.Fatalf("after shredding: %v", err)
	}
	var band string
	var minor int64
	if err := pool.QueryRow(ctx, `SELECT band, amount_minor_units FROM transfer_information WHERE transfer_id = $1`, transfer).Scan(&band, &minor); err != nil || band != "AT_OR_ABOVE_THRESHOLD" || minor != 150_000 {
		t.Fatalf("skeleton = %q, %d, %v", band, minor, err)
	}
}

func TestTravelStore_GetUnknown(t *testing.T) {
	if _, err := NewTravelStore(testPool(t)).Get(context.Background(), "nope-"+uuid.NewString()); !errors.Is(err, travel.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestKycStore_IdentityFirstDeclarationWins(t *testing.T) {
	ctx := context.Background()
	store := NewKycStore(testPool(t))
	user := newApplicant(t, store)

	if _, err := store.FirstIdentity(ctx, user); !errors.Is(err, kyc.ErrNotFound) {
		t.Fatalf("no identity yet: %v", err)
	}
	var first string
	for i, blob := range []string{"one", "two"} {
		id := uuid.NewString()
		if err := store.CreateSession(ctx, kyc.Session{ID: id, UserID: user, DocumentType: "PASSPORT", CountryCode: "NL"}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = id
		}
		if err := store.SaveIdentity(ctx, kyc.SealedIdentity{SessionID: id, UserID: user, Sealed: []byte(blob)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	got, err := store.FirstIdentity(ctx, user)
	if err != nil || got.SessionID != first || string(got.Sealed) != "one" {
		t.Fatalf("FirstIdentity = %+v, %v", got, err)
	}
	if _, err := store.pool.Exec(ctx, `UPDATE kyc_identities SET sealed = '\x00' WHERE user_id = $1`, user); err == nil {
		t.Fatal("kyc_identities must be append-only")
	}
}
