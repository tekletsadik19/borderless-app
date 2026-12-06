package referral

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type memStore struct {
	mu        sync.Mutex
	codes     map[string]string // user -> code
	refs      map[string]*Referral
	rewards   map[string]int64 // referral+party
	rewardsTo map[string]int64 // user -> total
}

func newMem() *memStore {
	return &memStore{codes: map[string]string{}, refs: map[string]*Referral{}, rewards: map[string]int64{}, rewardsTo: map[string]int64{}}
}

func (m *memStore) CodeOf(_ context.Context, u string) (string, bool, error) {
	c, ok := m.codes[u]
	return c, ok, nil
}
func (m *memStore) CreateCode(_ context.Context, u, c string) error {
	for _, x := range m.codes {
		if x == c {
			return ErrCodeTaken
		}
	}
	m.codes[u] = c
	return nil
}
func (m *memStore) OwnerOf(_ context.Context, c string) (string, bool, error) {
	for u, x := range m.codes {
		if x == c {
			return u, true, nil
		}
	}
	return "", false, nil
}
func (m *memStore) CreateReferral(_ context.Context, r Referral) (Referral, bool, error) {
	for _, x := range m.refs {
		if x.RefereeID == r.RefereeID {
			return *x, false, nil
		}
	}
	r.CreatedAt = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	m.refs[r.ID] = &r
	return r, true, nil
}
func (m *memStore) ReferralOf(_ context.Context, u string) (Referral, bool, error) {
	for _, x := range m.refs {
		if x.RefereeID == u {
			return *x, true, nil
		}
	}
	return Referral{}, false, nil
}
func (m *memStore) ListByReferrer(context.Context, string) ([]Referral, error) { return nil, nil }
func (m *memStore) Pending(context.Context, int) ([]Referral, error) {
	var out []Referral
	for _, x := range m.refs {
		if x.Status == Pending {
			out = append(out, *x)
		}
	}
	return out, nil
}
func (m *memStore) Settle(_ context.Context, id string, to Status, reason string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.refs[id]; r.Status == Pending {
		r.Status, r.Reason = to, reason
		return true, nil
	}
	return false, nil
}
func (m *memStore) CountRewarded(_ context.Context, referrer string) (int, error) {
	n := 0
	for _, x := range m.refs {
		if x.ReferrerID == referrer && x.Status == Rewarded {
			n++
		}
	}
	return n, nil
}
func (m *memStore) RecordRewards(_ context.Context, r Referral, amount int64) error {
	for _, p := range []struct{ party, user string }{{"a", r.ReferrerID}, {"b", r.RefereeID}} {
		k := r.ID + p.party
		if _, done := m.rewards[k]; !done {
			m.rewards[k] = amount
			m.rewardsTo[p.user] += amount
		}
	}
	return nil
}
func (m *memStore) Earned(_ context.Context, u string) (int64, error) { return m.rewardsTo[u], nil }

type fakeKYC map[string]bool

func (k fakeKYC) Verified(_ context.Context, u string) (bool, error) { return k[u], nil }

type fakeSends map[string]int64 // user -> largest completed transfer

func (s fakeSends) HasCompletedTransfer(_ context.Context, u string, min int64) (bool, error) {
	return s[u] >= min && s[u] > 0, nil
}

type fakeLedger struct {
	mu    sync.Mutex
	posts map[string][]Entry
}

func (l *fakeLedger) EnsureAccount(_ context.Context, t, id, cur, typ string) (string, error) {
	return t + "/" + id[:6], nil
}
func (l *fakeLedger) Post(_ context.Context, tx string, e []Entry) error {
	if _, err := uuid.Parse(tx); err != nil {
		return err
	}
	var d, c int64
	for _, x := range e {
		if x.Debit {
			d += x.AmountMinor
		} else {
			c += x.AmountMinor
		}
	}
	if d != c {
		return errors.New("unbalanced")
	}
	l.mu.Lock()
	l.posts[tx] = e // idempotent: a repeat replaces, never adds
	l.mu.Unlock()
	return nil
}

type env struct {
	svc *Service
	st  *memStore
	kyc fakeKYC
	snd fakeSends
	led *fakeLedger
	now time.Time
}

func newEnv() *env {
	e := &env{st: newMem(), kyc: fakeKYC{"alice": true}, snd: fakeSends{}, led: &fakeLedger{posts: map[string][]Entry{}}, now: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)}
	e.svc = &Service{Store: e.st, KYC: e.kyc, Sends: e.snd, Ledger: e.led, Now: func() time.Time { return e.now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return e
}

func (e *env) referBob(t *testing.T) Referral {
	t.Helper()
	code, err := e.svc.Code(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.svc.Redeem(context.Background(), "bob", code)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCode_OnlyVerifiedSendersAndStable(t *testing.T) {
	e := newEnv()
	if _, err := e.svc.Code(context.Background(), "mallory"); !errors.Is(err, ErrNotVerified) {
		t.Fatalf("%v", err)
	}
	a, _ := e.svc.Code(context.Background(), "alice")
	b, _ := e.svc.Code(context.Background(), "alice")
	if a == "" || a != b || len(a) != 8 {
		t.Fatalf("%q %q", a, b)
	}
}

func TestRedeem_AbuseControls(t *testing.T) {
	e := newEnv()
	code, _ := e.svc.Code(context.Background(), "alice")
	if _, err := e.svc.Redeem(context.Background(), "alice", code); !errors.Is(err, ErrOwnCode) {
		t.Fatalf("own code: %v", err)
	}
	if _, err := e.svc.Redeem(context.Background(), "bob", "NOPE"); !errors.Is(err, ErrUnknownCode) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := e.svc.Redeem(context.Background(), "bob", " "+code[:4]+code[4:]+" "); err != nil {
		t.Fatalf("whitespace: %v", err)
	}
	// bob already used alice's code; he cannot switch to carol's
	e.kyc["carol"] = true
	carol, _ := e.svc.Code(context.Background(), "carol")
	if _, err := e.svc.Redeem(context.Background(), "bob", carol); !errors.Is(err, ErrAlreadyReferred) {
		t.Fatalf("second code: %v", err)
	}
	// a circular pair is refused
	e.kyc["bob"] = true
	bobCode, _ := e.svc.Code(context.Background(), "bob")
	if _, err := e.svc.Redeem(context.Background(), "alice", bobCode); !errors.Is(err, ErrOwnCode) {
		t.Fatalf("circular: %v", err)
	}
}

// The done-when: a reward is paid once per verified referee, however often
// the job runs, and only after the referee is verified and has sent.
func TestProcess_PaidOncePerVerifiedReferee(t *testing.T) {
	e := newEnv()
	r := e.referBob(t)
	ctx := context.Background()
	if n, _ := e.svc.Process(ctx); n != 0 {
		t.Fatal("paid before the referee did anything")
	}
	e.kyc["bob"] = true
	if n, _ := e.svc.Process(ctx); n != 0 {
		t.Fatal("paid a verified referee who has not sent")
	}
	e.snd["bob"] = QualifyingAmount - 1
	if n, _ := e.svc.Process(ctx); n != 0 {
		t.Fatal("paid for a transfer under the minimum")
	}
	e.snd["bob"] = QualifyingAmount
	for i := 0; i < 3; i++ {
		_, _ = e.svc.Process(ctx)
	}
	if e.st.refs[r.ID].Status != Rewarded {
		t.Fatalf("status %s", e.st.refs[r.ID].Status)
	}
	if len(e.led.posts) != 1 {
		t.Fatalf("ledger postings = %d, want 1", len(e.led.posts))
	}
	if e.st.rewardsTo["alice"] != RewardEach || e.st.rewardsTo["bob"] != RewardEach {
		t.Fatalf("rewards %v", e.st.rewardsTo)
	}
}

func TestProcess_ExpiredAndReferrerNoLongerVerified(t *testing.T) {
	e := newEnv()
	r := e.referBob(t)
	e.now = e.now.Add(ExpiryAfter + 24*time.Hour)
	_, _ = e.svc.Process(context.Background())
	if got := e.st.refs[r.ID]; got.Status != Rejected || got.Reason != ReasonExpired {
		t.Fatalf("%+v", got)
	}

	e2 := newEnv()
	r2 := e2.referBob(t)
	e2.kyc["bob"], e2.snd["bob"] = true, QualifyingAmount
	e2.kyc["alice"] = false // lost verification after sharing
	_, _ = e2.svc.Process(context.Background())
	if got := e2.st.refs[r2.ID]; got.Status != Rejected || got.Reason != ReasonReferrerNotVerified || len(e2.led.posts) != 0 {
		t.Fatalf("%+v posts=%d", got, len(e2.led.posts))
	}
}

func TestProcess_CapPerReferrer(t *testing.T) {
	e := newEnv()
	code, _ := e.svc.Code(context.Background(), "alice")
	for i := 0; i <= MaxRewardedPerUser; i++ {
		u := "user" + strconv.Itoa(i)
		e.kyc[u], e.snd[u] = true, QualifyingAmount
		if _, err := e.svc.Redeem(context.Background(), u, code); err != nil {
			t.Fatal(err)
		}
		_, _ = e.svc.Process(context.Background())
	}
	var rewarded, capped int
	for _, r := range e.st.refs {
		switch {
		case r.Status == Rewarded:
			rewarded++
		case r.Reason == ReasonCapReached:
			capped++
		}
	}
	if rewarded != MaxRewardedPerUser || capped != 1 {
		t.Fatalf("rewarded=%d capped=%d", rewarded, capped)
	}
}
