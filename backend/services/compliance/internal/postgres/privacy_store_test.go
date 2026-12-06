package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/borderless/backend/libs/piivault"
	"github.com/borderless/backend/services/compliance/internal/compliance"
	"github.com/borderless/backend/services/compliance/internal/kyc"
	"github.com/borderless/backend/services/compliance/internal/privacy"
	"github.com/borderless/backend/services/compliance/internal/travel"
)

// vaultIdentity keeps the declared identity sealed in the vault, as the KYC
// service does, so it becomes unavailable when the subject is shredded.
type vaultIdentity struct {
	v      *piivault.Vault
	sealed []byte
}

func (i *vaultIdentity) PayerIdentity(ctx context.Context, userID string) (kyc.PayerIdentity, error) {
	plain, err := i.v.Open(ctx, userID, "kyc.identity", i.sealed)
	if err != nil {
		return kyc.PayerIdentity{}, kyc.ErrIdentityUnavailable
	}
	return kyc.PayerIdentity{Name: string(plain), DateOfBirth: "1990-04-02", CountryCode: "NL", Verified: true}, nil
}

// A subject is exported while retained, can not send once closed, is shredded
// only when retention ends, and is unreadable everywhere afterwards.
func TestPrivacy_ExportThenRetentionThenShred(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	vault := testVault(t)
	user := "user-" + uuid.NewString()

	ident := &vaultIdentity{v: vault}
	var err error
	if ident.sealed, err = vault.Seal(ctx, user, "kyc.identity", []byte("Selam Tesfaye")); err != nil {
		t.Fatal(err)
	}
	trv := &travel.Service{Store: NewTravelStore(pool), Identities: ident, Sealer: vault}
	if _, err := trv.Make(ctx, "tr-"+uuid.NewString(), user, 150_000, "EUR", travel.Payee{Name: "Almaz Tadesse", Account: "telebirr:911000000"}); err != nil {
		t.Fatal(err)
	}
	if err := NewStore(pool).RecordCheck(ctx, "tr-x"+uuid.NewString(), user, compliance.Money{AmountMinorUnits: 150_000, Currency: "EUR"}, compliance.OutcomeApproved); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	svc := &privacy.Service{Store: NewPrivacyStore(pool), Shredder: vault, Travel: trv, Identity: ident, Now: func() time.Time { return now }}

	// 1. access request: readable, with what is withheld said out loud
	ex, err := svc.Export(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if ex.Erased || ex.Identity == nil || ex.Identity.Name != "Selam Tesfaye" || len(ex.Transfers) != 1 ||
		ex.Transfers[0].Payee != "Almaz Tadesse" || ex.Transfers[0].PayerBorn != "1990-04-02" || len(ex.Withheld) == 0 {
		t.Fatalf("export = %+v", ex)
	}

	// 2. erasure request: recorded, retained 5 years after last activity, account restricted
	if r, _ := svc.Restricted(ctx, user); r {
		t.Fatal("restricted before any request")
	}
	req, err := svc.RequestErasure(ctx, user, "user asked")
	if err != nil {
		t.Fatal(err)
	}
	if want := now.AddDate(privacy.RetentionYears, 0, 0); req.RetainUntil.Before(now.AddDate(4, 11, 0)) || req.RetainUntil.After(want.Add(time.Minute)) {
		t.Fatalf("retain until %v", req.RetainUntil)
	}
	if r, _ := svc.Restricted(ctx, user); !r {
		t.Fatal("a closed account must be restricted")
	}
	if again, _ := svc.RequestErasure(ctx, user, "different reason"); again.Reason != "user asked" {
		t.Fatal("a second request replaced the first")
	}

	// 3. inside retention nothing is destroyed
	// (the database is shared with other tests, so look at this user's own request)
	if _, err := svc.ProcessDue(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := svc.Store.GetRequest(ctx, user); !got.ShreddedAt.IsZero() {
		t.Fatal("destroyed inside the retention period")
	}
	if ex, _ = svc.Export(ctx, user); ex.Identity == nil || ex.Erased {
		t.Fatalf("data lost inside retention: %+v", ex)
	}

	// 4. retention over: shredded, unreadable, the audit skeleton stays
	now = now.AddDate(6, 0, 0)
	if _, err := svc.ProcessDue(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := svc.Store.GetRequest(ctx, user); got.ShreddedAt.IsZero() {
		t.Fatal("not destroyed after the retention period")
	}
	if _, err := svc.ProcessDue(ctx, 1000); err != nil { // a second run is harmless
		t.Fatal(err)
	}
	ex, err = svc.Export(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if !ex.Erased || ex.Identity != nil || len(ex.Transfers) != 1 || !ex.Transfers[0].Unreadable || ex.Transfers[0].Payee != "" || ex.Transfers[0].AmountMinor != 150_000 {
		t.Fatalf("export after erasure = %+v", ex)
	}
	if _, err := vault.Open(ctx, user, "kyc.identity", ident.sealed); !errors.Is(err, piivault.ErrShredded) {
		t.Fatalf("open after shred = %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE erasure_requests SET reason = 'x' WHERE user_id = $1`, user); err == nil {
		t.Fatal("erasure requests must be append-only")
	}
}

func TestPrivacy_NoActivityIsDueAtOnce(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	now := time.Now()
	svc := &privacy.Service{Store: NewPrivacyStore(pool), Shredder: testVault(t), Now: func() time.Time { return now }}
	user := "user-" + uuid.NewString()
	req, err := svc.RequestErasure(ctx, user, "never used")
	if err != nil || !req.RetainUntil.Equal(now) && req.RetainUntil.Sub(now) > time.Second {
		t.Fatalf("%+v, %v", req, err)
	}
	if _, err := svc.RequestErasure(ctx, "", "x"); err == nil {
		t.Fatal("anonymous request accepted")
	}
}
