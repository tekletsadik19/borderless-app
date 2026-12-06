package travel

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/borderless/backend/libs/tfr"
	"github.com/borderless/backend/services/compliance/internal/kyc"
)

type memStore struct {
	mu   sync.Mutex
	rows map[string]Row
	puts int
}

func (m *memStore) Put(_ context.Context, r Row) (Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.rows[r.TransferID]; ok {
		return old, nil
	}
	if m.rows == nil {
		m.rows = map[string]Row{}
	}
	m.rows[r.TransferID] = r
	m.puts++
	return r, nil
}

func (m *memStore) Get(_ context.Context, id string) (Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.rows[id]; ok {
		return r, nil
	}
	return Row{}, ErrNotFound
}

type ids struct {
	id  kyc.PayerIdentity
	err error
}

func (i ids) PayerIdentity(context.Context, string) (kyc.PayerIdentity, error) { return i.id, i.err }

type sealer struct{ erased bool }

func (s *sealer) Seal(_ context.Context, sub, f string, p []byte) ([]byte, error) {
	return append([]byte(sub+"|"+f+"|"), p...), nil
}

func (s *sealer) Open(_ context.Context, sub, f string, c []byte) ([]byte, error) {
	if s.erased {
		return nil, errors.New("erased")
	}
	pre := []byte(sub + "|" + f + "|")
	if !bytes.HasPrefix(c, pre) {
		return nil, errors.New("bad ciphertext")
	}
	return bytes.TrimPrefix(c, pre), nil
}

func verified() kyc.PayerIdentity {
	return kyc.PayerIdentity{Name: "Selam Tesfaye", DateOfBirth: "1990-04-02", CountryCode: "NL", Verified: true}
}

var payee = Payee{Name: "Almaz Tadesse", Account: "telebirr:911000000"}

func svc(id ids) (*Service, *memStore, *sealer) {
	st, sl := &memStore{}, &sealer{}
	return &Service{Store: st, Identities: id, Sealer: sl}, st, sl
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("want a *Refusal, got %v", err)
	}
	return r.Code
}

func TestMake_BandsAndContent(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		minor int64
		band  tfr.Band
	}{{"below", 99_999, tfr.BandBelowThreshold}, {"at threshold", 100_000, tfr.BandAtOrAboveThreshold}} {
		s, st, _ := svc(ids{id: verified()})
		rec, err := s.Make(ctx, "t-"+c.name, "u1", c.minor, "EUR", payee)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if rec.Band != c.band || rec.Info.PayerName != "Selam Tesfaye" || rec.Info.PayeeName != "Almaz Tadesse" ||
			rec.Info.PayerAccount != "wallet:u1" || rec.Info.PayerCustomerID != "u1" || rec.Info.PayeeAccount != "telebirr:911000000" ||
			rec.Info.PayerDateOfBirth != "1990-04-02" || !rec.Info.PayerIdentityVerified {
			t.Fatalf("%s: record %+v", c.name, rec)
		}
		// Personal data is only in the sealed blob.
		row := st.rows["t-"+c.name]
		for _, pii := range []string{"Selam", "Almaz", "1990", "911000000"} {
			if bytes.Contains([]byte(row.PayerAccount+row.PayerCustomerID+row.Currency), []byte(pii)) {
				t.Fatalf("%s: %q leaked into clear columns", c.name, pii)
			}
		}
	}
}

func TestMake_RefusesIncompleteInformation(t *testing.T) {
	ctx := context.Background()
	unverified := verified()
	unverified.Verified = false
	noDOB := verified()
	noDOB.DateOfBirth = ""

	cases := []struct {
		name  string
		id    ids
		minor int64
		payee Payee
		code  string
	}{
		{"payer not verified", ids{id: unverified}, 5_000, payee, CodePayerNotVerified},
		{"no identity on record", ids{err: kyc.ErrIdentityUnavailable}, 5_000, payee, CodePayerInfoMissing},
		{"no payee name", ids{id: verified()}, 5_000, Payee{Account: "telebirr:9"}, CodePayeeInfoMissing},
		{"no payee account", ids{id: verified()}, 5_000, Payee{Name: "A"}, CodePayeeInfoMissing},
		{"date of birth missing at the threshold", ids{id: noDOB}, 100_000, payee, CodePayerInfoMissing},
	}
	for _, c := range cases {
		s, st, _ := svc(c.id)
		_, err := s.Make(ctx, "t1", "u1", c.minor, "EUR", c.payee)
		if got := refusal(t, err); got != c.code {
			t.Errorf("%s: code %s, want %s", c.name, got, c.code)
		}
		if len(st.rows) != 0 {
			t.Errorf("%s: a refused transfer must leave no record", c.name)
		}
	}

	// The same missing date of birth does not matter below the threshold.
	s, _, _ := svc(ids{id: noDOB})
	if _, err := s.Make(ctx, "t2", "u1", 99_999, "EUR", payee); err != nil {
		t.Fatalf("below threshold needs no date of birth: %v", err)
	}
}

func TestMake_ImmutablePerTransfer(t *testing.T) {
	ctx := context.Background()
	s, st, _ := svc(ids{id: verified()})
	first, err := s.Make(ctx, "t1", "u1", 5_000, "EUR", payee)
	if err != nil {
		t.Fatal(err)
	}

	// The recipient is renamed and the sender's details change: the retry
	// still returns what was recorded.
	renamed := Payee{Name: "Someone Else", Account: "telebirr:900000000"}
	s.Identities = ids{id: kyc.PayerIdentity{Name: "Changed Name", DateOfBirth: "1980-01-01", CountryCode: "DE", Verified: true}}
	again, err := s.Make(ctx, "t1", "u1", 9_999_999, "EUR", renamed)
	if err != nil {
		t.Fatal(err)
	}
	if again.Info != first.Info || again.Band != first.Band || again.AmountMinor != first.AmountMinor || st.puts != 1 {
		t.Fatalf("record changed on retry: %+v vs %+v (puts %d)", again, first, st.puts)
	}
}

func TestGet(t *testing.T) {
	ctx := context.Background()
	s, _, sl := svc(ids{id: verified()})
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown transfer: %v", err)
	}
	if _, err := s.Make(ctx, "t1", "u1", 100_000, "EUR", payee); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Get(ctx, "t1")
	if err != nil || rec.Info.PayeeName != "Almaz Tadesse" {
		t.Fatalf("Get: %+v, %v", rec, err)
	}
	sl.erased = true
	if _, err := s.Get(ctx, "t1"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("erased payer must make the record unreadable: %v", err)
	}
}

func TestMake_OtherCurrencyIsStricterBand(t *testing.T) {
	ctx := context.Background()
	s, _, _ := svc(ids{id: verified()})
	rec, err := s.Make(ctx, "t1", "u1", 10, "USD", payee)
	if err != nil || rec.Band != tfr.BandAtOrAboveThreshold {
		t.Fatalf("%+v, %v", rec, err)
	}
}
