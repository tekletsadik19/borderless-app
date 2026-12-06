package kyc

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/borderless/backend/libs/adapters"
)

// fakeSealer "encrypts" by prefixing the subject and field, and can erase a
// subject like crypto-shredding does.
type fakeSealer struct{ erased map[string]bool }

func (f *fakeSealer) Seal(_ context.Context, subject, field string, plain []byte) ([]byte, error) {
	return append([]byte("sealed:"+subject+":"+field+":"), plain...), nil
}

func (f *fakeSealer) Open(_ context.Context, subject, field string, sealed []byte) ([]byte, error) {
	if f.erased[subject] {
		return nil, errors.New("subject erased")
	}
	prefix := []byte("sealed:" + subject + ":" + field + ":")
	if !bytes.HasPrefix(sealed, prefix) {
		return nil, errors.New("wrong subject or field")
	}
	return bytes.TrimPrefix(sealed, prefix), nil
}

func verify(t *testing.T, svc *Service, userID string, d Details) {
	t.Helper()
	ctx := context.Background()
	res, err := svc.Start(ctx, userID, adapters.DocumentPassport, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []PhotoKind{PhotoDocumentFront, PhotoSelfie} {
		if err := svc.Upload(ctx, userID, res.SessionID, k, jpeg); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Submit(ctx, userID, res.SessionID); err != nil {
		t.Fatal(err)
	}
}

func TestPayerIdentity_SealedAndVerified(t *testing.T) {
	ctx := context.Background()
	c, st := newClock(), newMemStore()
	v := &fakeVendor{review: adapters.Review{Status: adapters.ReviewPending, Simulated: true}}
	svc := c.service(st, v)
	svc.Sealer = &fakeSealer{erased: map[string]bool{}}

	if _, err := svc.PayerIdentity(ctx, "u1"); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("before any verification: %v", err)
	}

	verify(t, svc, "u1", details("Tesfaye"))
	id, err := svc.PayerIdentity(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if id.Name != "Selam Tesfaye" || id.DateOfBirth != "1990-04-02" || id.CountryCode != "NL" || id.Verified {
		t.Fatalf("pending identity: %+v", id)
	}
	if bytes.Contains(st.identities[0].Sealed, []byte("1990")) && !bytes.HasPrefix(st.identities[0].Sealed, []byte("sealed:")) {
		t.Fatal("identity was stored unsealed")
	}

	v.review = adapters.Review{Status: adapters.ReviewApproved, Simulated: true}
	c.advance(time.Minute) // a stale PENDING is re-checked with the vendor
	if _, err := svc.Status(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if id, _ = svc.PayerIdentity(ctx, "u1"); !id.Verified {
		t.Fatalf("approved review must make the identity verified: %+v", id)
	}
}

func TestPayerIdentity_FirstDeclarationWins(t *testing.T) {
	ctx := context.Background()
	c, st := newClock(), newMemStore()
	v := &fakeVendor{review: adapters.Review{Status: adapters.ReviewRetry, RejectLabels: []string{"UNSATISFACTORY_PHOTOS"}, Simulated: true}}
	svc := c.service(st, v)
	svc.Sealer = &fakeSealer{erased: map[string]bool{}}

	verify(t, svc, "u1", details("Tesfaye"))
	// The vendor applicant is never recreated, so a different name declared
	// on the retry is not what the vendor checked.
	if _, err := svc.Start(ctx, "u1", adapters.DocumentPassport, details("Someone-Else")); err != nil {
		t.Fatal(err)
	}
	id, err := svc.PayerIdentity(ctx, "u1")
	if err != nil || id.Name != "Selam Tesfaye" {
		t.Fatalf("identity = %+v, %v; want the first declaration", id, err)
	}
}

func TestPayerIdentity_ErasedOrUnsealed(t *testing.T) {
	ctx := context.Background()
	c, st := newClock(), newMemStore()
	v := &fakeVendor{review: adapters.Review{Status: adapters.ReviewApproved, Simulated: true}}
	sealer := &fakeSealer{erased: map[string]bool{}}
	svc := c.service(st, v)
	svc.Sealer = sealer
	verify(t, svc, "u1", details("Tesfaye"))

	sealer.erased["u1"] = true
	if _, err := svc.PayerIdentity(ctx, "u1"); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("erased user: %v", err)
	}

	// No Sealer: nothing is stored and nothing is readable (fails closed).
	st2 := newMemStore()
	bare := c.service(st2, v)
	verify(t, bare, "u2", details("Tesfaye"))
	if len(st2.identities) != 0 {
		t.Fatal("identity stored without a Sealer")
	}
	if _, err := bare.PayerIdentity(ctx, "u2"); !errors.Is(err, ErrIdentityUnavailable) {
		t.Fatalf("no sealer: %v", err)
	}
}
