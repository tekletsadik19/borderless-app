package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type memStore struct {
	prefs    map[string]Preferences
	devices  map[string][]Device
	rows     map[string]*Delivery
	removed  []string
	finished map[string]Status
}

func newMem() *memStore {
	return &memStore{prefs: map[string]Preferences{}, devices: map[string][]Device{}, rows: map[string]*Delivery{}, finished: map[string]Status{}}
}

func (m *memStore) Preferences(_ context.Context, u string) (Preferences, error) {
	if p, ok := m.prefs[u]; ok {
		return p, nil
	}
	return DefaultPreferences(), nil
}
func (m *memStore) SetPreferences(_ context.Context, u string, p Preferences) error {
	m.prefs[u] = p
	return nil
}
func (m *memStore) Devices(_ context.Context, u string) ([]Device, error) { return m.devices[u], nil }
func (m *memStore) AddDevice(_ context.Context, d Device) error {
	m.devices[d.UserID] = append(m.devices[d.UserID], d)
	return nil
}
func (m *memStore) RemoveDevice(context.Context, string, string) error { return nil }
func (m *memStore) RemoveToken(_ context.Context, t string) error {
	m.removed = append(m.removed, t)
	for u, ds := range m.devices {
		var keep []Device
		for _, d := range ds {
			if d.Token != t {
				keep = append(keep, d)
			}
		}
		m.devices[u] = keep
	}
	return nil
}
func (m *memStore) key(e, u string) string { return e + "|" + u }
func (m *memStore) Begin(_ context.Context, d Delivery) (Delivery, bool, error) {
	k := m.key(d.EventID, d.UserID)
	if have, ok := m.rows[k]; ok {
		if have.Status == Failed {
			have.Status = "CLAIMED"
			return d, false, nil
		}
		return *have, true, nil
	}
	d.Status = "CLAIMED"
	m.rows[k] = &d
	return d, false, nil
}
func (m *memStore) Finish(_ context.Context, e, u string, s Status, _, _ string) error {
	m.rows[m.key(e, u)].Status = s
	m.finished[m.key(e, u)] = s
	return nil
}
func (m *memStore) Defer(_ context.Context, e, u string, at time.Time) error {
	r := m.rows[m.key(e, u)]
	r.Status, r.DeliverAt = Deferred, at
	return nil
}
func (m *memStore) ClaimDue(_ context.Context, now time.Time, _ int) ([]Delivery, error) {
	var out []Delivery
	for _, r := range m.rows {
		if r.Status == Deferred && !r.DeliverAt.After(now) {
			r.Status = "CLAIMED"
			out = append(out, *r)
		}
	}
	return out, nil
}

type fakeProvider struct {
	sent []Message
	to   []string
	err  map[string]error
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Send(_ context.Context, d Device, m Message) error {
	if e := f.err[d.Token]; e != nil {
		return e
	}
	f.sent = append(f.sent, m)
	f.to = append(f.to, d.Token)
	return nil
}

func newSvc(now time.Time) (*Service, *memStore, *fakeProvider) {
	st, pr := newMem(), &fakeProvider{err: map[string]error{}}
	st.devices["u1"] = []Device{{UserID: "u1", Platform: IOS, Token: "tok1"}}
	return &Service{Store: st, Provider: pr, Now: func() time.Time { return now }}, st, pr
}

var noon = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestNotify_SendsOnceInThePersonsLanguage(t *testing.T) {
	svc, st, pr := newSvc(noon)
	st.prefs["u1"] = Preferences{Locale: Amharic, PushEnabled: true, QuietStart: -1, QuietEnd: -1}
	params := map[string]string{"recipient": "Tigist"}

	got, dup, err := svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, params)
	if err != nil || got != Sent || dup {
		t.Fatalf("%v %v %v", got, dup, err)
	}
	if len(pr.sent) != 1 || !strings.Contains(pr.sent[0].Body, "Tigist") || !strings.Contains(pr.sent[0].Title, "ገንዘቡ") {
		t.Fatalf("sent = %+v", pr.sent)
	}
	// the producer repeats the event: nothing more is sent
	got, dup, err = svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, params)
	if err != nil || got != Sent || !dup || len(pr.sent) != 1 {
		t.Fatalf("repeat: %v %v %v sent=%d", got, dup, err, len(pr.sent))
	}
}

func TestNotify_PushOffSuppressesButSecurityAlwaysGoes(t *testing.T) {
	svc, st, pr := newSvc(noon)
	st.prefs["u1"] = Preferences{Locale: English, PushEnabled: false, QuietStart: -1, QuietEnd: -1}
	if got, _, _ := svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, map[string]string{"recipient": "X"}); got != Suppressed {
		t.Fatalf("push off: %v", got)
	}
	if got, _, _ := svc.Notify(context.Background(), "ev2", "u1", SecurityNewDevice, nil); got != Sent {
		t.Fatalf("security with push off: %v", got)
	}
	if len(pr.sent) != 1 {
		t.Fatalf("sent %d", len(pr.sent))
	}
}

func TestNotify_QuietHoursDeferThenSendWhenTheyEnd(t *testing.T) {
	// 23:00 to 07:00 local, person at UTC+3; it is 21:30 UTC = 00:30 local.
	at := time.Date(2026, 1, 1, 21, 30, 0, 0, time.UTC)
	svc, st, pr := newSvc(at)
	st.prefs["u1"] = Preferences{Locale: English, PushEnabled: true, QuietStart: 23 * 60, QuietEnd: 7 * 60, UTCOffset: 180}

	if got, _, _ := svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, map[string]string{"recipient": "X"}); got != Deferred {
		t.Fatalf("in quiet hours: %v", got)
	}
	if got, _, _ := svc.Notify(context.Background(), "sec", "u1", SecurityNewDevice, nil); got != Sent {
		t.Fatalf("security in quiet hours: %v", got)
	}
	if len(pr.sent) != 1 {
		t.Fatal("only the security alert may go now")
	}
	// the dispatcher at 04:01 UTC (07:01 local) sends it
	svc.Now = func() time.Time { return time.Date(2026, 1, 2, 4, 1, 0, 0, time.UTC) }
	if n, err := svc.SendDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("SendDue = %d, %v", n, err)
	}
	if len(pr.sent) != 2 {
		t.Fatalf("sent %d", len(pr.sent))
	}
	if n, _ := svc.SendDue(context.Background(), 10); n != 0 {
		t.Fatal("sent twice")
	}
}

func TestNotify_NoDeviceAndDeadTokens(t *testing.T) {
	svc, st, pr := newSvc(noon)
	if got, _, _ := svc.Notify(context.Background(), "ev0", "nobody", TransferFailed, map[string]string{"recipient": "X"}); got != NoDevice {
		t.Fatalf("no device: %v", got)
	}
	st.devices["u1"] = []Device{{UserID: "u1", Platform: IOS, Token: "dead"}, {UserID: "u1", Platform: IOS, Token: "live"}}
	pr.err["dead"] = ErrBadToken
	if got, _, _ := svc.Notify(context.Background(), "ev1", "u1", TransferFailed, map[string]string{"recipient": "X"}); got != Sent {
		t.Fatalf("one live token: %v", got)
	}
	if len(st.removed) != 1 || st.removed[0] != "dead" || len(pr.to) != 1 || pr.to[0] != "live" {
		t.Fatalf("removed %v, sent to %v", st.removed, pr.to)
	}
}

func TestNotify_ProviderFailureCanBeRetriedWithTheSameEvent(t *testing.T) {
	svc, _, pr := newSvc(noon)
	pr.err["tok1"] = errors.New("apns down")
	params := map[string]string{"recipient": "X"}
	if got, _, err := svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, params); err != nil || got != Failed {
		t.Fatalf("%v %v", got, err)
	}
	delete(pr.err, "tok1")
	got, dup, err := svc.Notify(context.Background(), "ev1", "u1", TransferCompleted, params)
	if err != nil || got != Sent || dup || len(pr.sent) != 1 {
		t.Fatalf("retry: %v dup=%v %v sent=%d", got, dup, err, len(pr.sent))
	}
}

func TestNotify_RejectsBadRequests(t *testing.T) {
	svc, _, _ := newSvc(noon)
	for name, call := range map[string]func() error{
		"no event": func() error {
			_, _, e := svc.Notify(context.Background(), "", "u1", TransferCompleted, map[string]string{"recipient": "X"})
			return e
		},
		"no user": func() error {
			_, _, e := svc.Notify(context.Background(), "e", "", TransferCompleted, map[string]string{"recipient": "X"})
			return e
		},
		"unknown kind":   func() error { _, _, e := svc.Notify(context.Background(), "e", "u1", Kind("NOPE"), nil); return e },
		"missing params": func() error { _, _, e := svc.Notify(context.Background(), "e", "u1", TransferCompleted, nil); return e },
	} {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
