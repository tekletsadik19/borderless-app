package recipients

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type memStore struct {
	mu   sync.Mutex
	rows []Recipient
}

func (m *memStore) Insert(_ context.Context, r Recipient) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.rows {
		if x.UserID == r.UserID && x.Rail == r.Rail && x.AccountRef == r.AccountRef && x.BankCode == r.BankCode {
			return ErrDuplicate
		}
	}
	m.rows = append(m.rows, r)
	return nil
}

func (m *memStore) List(_ context.Context, userID string) ([]Recipient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Recipient
	for _, r := range m.rows {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) Get(_ context.Context, userID, id string) (Recipient, error) {
	for _, r := range m.rows {
		if r.UserID == userID && r.ID == id {
			return r, nil
		}
	}
	return Recipient{}, ErrNotFound
}

func (m *memStore) Rename(ctx context.Context, userID, id, name string) (Recipient, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.rows {
		if r.UserID == userID && r.ID == id {
			m.rows[i].DisplayName = name
			return m.rows[i], nil
		}
	}
	return Recipient{}, ErrNotFound
}

func (m *memStore) Remove(_ context.Context, userID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.rows {
		if r.UserID == userID && r.ID == id {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (m *memStore) CountActive(ctx context.Context, userID string) (int, error) {
	rs, _ := m.List(ctx, userID)
	return len(rs), nil
}

type fakeNames struct {
	names map[string]string
	down  bool
	calls []string
}

func (f *fakeNames) ResolveName(_ context.Context, rail Rail, ref, bank string) (string, bool, error) {
	f.calls = append(f.calls, string(rail)+":"+ref)
	if f.down {
		return "", false, ErrLookupUnavailable
	}
	n, ok := f.names[ref]
	return n, ok, nil
}

func newService() (*Service, *memStore, *fakeNames) {
	store := &memStore{}
	names := &fakeNames{names: map[string]string{"911223344": "Tigist Alemu", "700556677": "Dawit Bekele", "1000123456789": "Hana Girma"}}
	n := 0
	return &Service{
		Store: store, Names: names,
		NewID: func() string { n++; return fmt.Sprintf("r%d", n) },
		Now:   func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) },
	}, store, names
}

func TestNormalizeAccount(t *testing.T) {
	cases := []struct {
		rail      Rail
		ref, bank string
		want      string
		ok        bool
	}{
		{RailTelebirr, "+251 911 22 33 44", "", "911223344", true},
		{RailTelebirr, "0911223344", "", "911223344", true},
		{RailTelebirr, "911223344", "", "911223344", true},
		{RailTelebirr, "700556677", "", "", false}, // Safaricom number on telebirr
		{RailMpesa, "0700-556-677", "", "700556677", true},
		{RailMpesa, "911223344", "", "", false},
		{RailKacha, "91122334", "", "", false}, // too short
		{RailYaya, "91122334a", "", "", false},
		{RailBank, "1000 1234 56789", "cbe", "1000123456789", true},
		{RailBank, "1000123456789", "", "", false}, // bank code required
		{RailBank, "1234", "CBE", "", false},
		{RailCashPickup, "adama", "", "adama", true},
		{RailCashPickup, "nowhere", "", "", false},
		{Rail("paypal"), "x", "", "", false},
	}
	for _, c := range cases {
		got, err := NormalizeAccount(c.rail, c.ref, c.bank)
		if c.ok != (err == nil) {
			t.Errorf("%s %q: err = %v, want ok=%v", c.rail, c.ref, err, c.ok)
			continue
		}
		if c.ok && got.AccountRef != c.want {
			t.Errorf("%s %q: ref = %q, want %q", c.rail, c.ref, got.AccountRef, c.want)
		}
		if !c.ok && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s %q: err = %v, want ErrInvalid", c.rail, c.ref, err)
		}
	}
}

func TestAdd_ChecksTheNameServerSideAndStoresThePartnersSpelling(t *testing.T) {
	svc, _, names := newService()
	ctx := context.Background()

	r, err := svc.Add(ctx, "u1", RailTelebirr, "+251911223344", "", "  Mom ", "tigist  alemu")
	if err != nil {
		t.Fatal(err)
	}
	if r.AccountRef != "911223344" || r.DisplayName != "Mom" || r.ResolvedName != "Tigist Alemu" {
		t.Fatalf("saved %+v", r)
	}
	if len(names.calls) != 1 {
		t.Fatalf("name checks = %d, want 1 (done server-side on add)", len(names.calls))
	}

	if _, err := svc.Add(ctx, "u1", RailTelebirr, "911223344", "", "Mom", "Someone Else"); !errors.Is(err, ErrNameMismatch) {
		t.Fatalf("wrong confirmed name: err = %v", err)
	}
	if _, err := svc.Add(ctx, "u1", RailTelebirr, "922222222", "", "X", "Anyone"); !errors.Is(err, ErrNameMismatch) {
		t.Fatalf("unknown account: err = %v", err)
	}
}

func TestVerify_RechecksThePartnerNameBeforePayment(t *testing.T) {
	svc, store, names := newService()
	r, err := svc.Add(context.Background(), "u1", RailTelebirr, "911223344", "", "Mom", "Tigist Alemu")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Verify(context.Background(), "u1", r.ID); err != nil {
		t.Fatal("unchanged partner name rejected: ", err)
	}
	names.names["911223344"] = "Someone Else"
	if _, err := svc.Verify(context.Background(), "u1", r.ID); !errors.Is(err, ErrNameMismatch) {
		t.Fatalf("changed partner name accepted: %v", err)
	}
	if _, err := svc.Verify(context.Background(), "u2", r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-sender verification returned %v", err)
	}
	if len(store.rows) != 1 || len(names.calls) != 3 {
		t.Fatalf("verification mutated state: rows=%d lookups=%d", len(store.rows), len(names.calls))
	}
}

func TestAdd_DuplicateIsPerSender(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	if _, err := svc.Add(ctx, "u1", RailMpesa, "700556677", "", "Dawit", "Dawit Bekele"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, "u1", RailMpesa, "0700556677", "", "Brother", "Dawit Bekele"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("same account, other formatting: err = %v", err)
	}
	if _, err := svc.Add(ctx, "u2", RailMpesa, "700556677", "", "Dawit", "Dawit Bekele"); err != nil {
		t.Fatalf("another sender may save the same account: %v", err)
	}
}

func TestAdd_CashPickupHasNoLookup(t *testing.T) {
	svc, _, names := newService()
	r, err := svc.Add(context.Background(), "u1", RailCashPickup, "bahirDar", "", "Aunt", "Almaz Tadesse")
	if err != nil {
		t.Fatal(err)
	}
	if r.ResolvedName != "Almaz Tadesse" || len(names.calls) != 0 {
		t.Fatalf("saved %+v with %d lookups", r, len(names.calls))
	}
}

func TestAdd_LookupDownIsNotAMismatch(t *testing.T) {
	svc, _, names := newService()
	names.down = true
	_, err := svc.Add(context.Background(), "u1", RailTelebirr, "911223344", "", "Mom", "Tigist Alemu")
	if !errors.Is(err, ErrLookupUnavailable) {
		t.Fatalf("err = %v, want ErrLookupUnavailable", err)
	}
}

func TestAdd_Limit(t *testing.T) {
	svc, store, _ := newService()
	for i := range MaxPerSender {
		store.rows = append(store.rows, Recipient{ID: fmt.Sprint(i), UserID: "u1", Rail: RailCashPickup, AccountRef: fmt.Sprint(i)})
	}
	_, err := svc.Add(context.Background(), "u1", RailCashPickup, "adama", "", "A", "B C")
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("err = %v, want ErrLimit", err)
	}
}

func TestAdd_RejectsBadNames(t *testing.T) {
	svc, _, _ := newService()
	for _, display := range []string{"", "   ", "a\x00b", string(make([]rune, 41))} {
		if _, err := svc.Add(context.Background(), "u1", RailCashPickup, "adama", "", display, "Almaz Tadesse"); !errors.Is(err, ErrInvalid) {
			t.Errorf("display %q: err = %v", display, err)
		}
	}
}

func TestRenameAndRemove_AreScopedToTheSender(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	r, _ := svc.Add(ctx, "u1", RailCashPickup, "adama", "", "Aunt", "Almaz Tadesse")

	if _, err := svc.Rename(ctx, "u2", r.ID, "Mine now"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other sender rename: err = %v", err)
	}
	if err := svc.Remove(ctx, "u2", r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other sender remove: err = %v", err)
	}
	got, err := svc.Rename(ctx, "u1", r.ID, "Auntie")
	if err != nil || got.DisplayName != "Auntie" || got.ResolvedName != "Almaz Tadesse" {
		t.Fatalf("rename: %+v, %v", got, err)
	}
	if err := svc.Remove(ctx, "u1", r.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := svc.List(ctx, "u1"); len(list) != 0 {
		t.Fatalf("after remove: %+v", list)
	}
}
