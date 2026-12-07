package chat

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type memStore struct {
	mu      sync.Mutex
	threads map[string]*Thread
	msgs    []*Message
	media   map[string]Media
	seq     map[string]int64
}

func newMem() *memStore {
	return &memStore{threads: map[string]*Thread{}, media: map[string]Media{}, seq: map[string]int64{}}
}

func (m *memStore) CreateThread(_ context.Context, id string, members []string, pair string) (Thread, bool, error) {
	for _, t := range m.threads {
		if pair != "" && t.CreatedAt.IsZero() == false && strings.Join(t.Members, "|") == strings.Join(members, "|") {
			return *t, false, nil
		}
	}
	t := &Thread{ID: id, Members: members, CreatedAt: time.Now()}
	m.threads[id] = t
	return *t, true, nil
}
func (m *memStore) Thread(_ context.Context, u, id string) (Thread, error) {
	t, ok := m.threads[id]
	if !ok {
		return Thread{}, ErrNotFound
	}
	for _, x := range t.Members {
		if x == u {
			return *t, nil
		}
	}
	return Thread{}, ErrNotFound
}
func (m *memStore) Threads(context.Context, string) ([]Thread, error) { return nil, nil }
func (m *memStore) AddMessage(_ context.Context, msg Message) (Message, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.msgs {
		if x.ThreadID == msg.ThreadID && x.SenderID == msg.SenderID && x.Key == msg.Key {
			return *x, false, nil
		}
	}
	m.seq[msg.ThreadID]++
	msg.Seq = m.seq[msg.ThreadID]
	m.msgs = append(m.msgs, &msg)
	return msg, true, nil
}
func (m *memStore) Messages(context.Context, string, int64, int) ([]Message, error) { return nil, nil }
func (m *memStore) Message(_ context.Context, id string) (Message, error) {
	for _, x := range m.msgs {
		if x.ID == id {
			return *x, nil
		}
	}
	return Message{}, ErrNotFound
}
func (m *memStore) ReadSeqs(context.Context, string) (map[string]int64, error) { return nil, nil }
func (m *memStore) MarkRead(context.Context, string, string, int64) error      { return nil }
func (m *memStore) Decide(_ context.Context, id string, from, to RequestStatus, by, reason string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.msgs {
		if x.ID == id && x.Status == from {
			x.Status, x.DecidedBy, x.DeclineReason = to, by, reason
			return true, nil
		}
	}
	return false, nil
}
func (m *memStore) SetTransfer(_ context.Context, id, tid string) error {
	for _, x := range m.msgs {
		if x.ID == id {
			x.TransferID = tid
		}
	}
	return nil
}
func (m *memStore) SaveMedia(_ context.Context, md Media) error { m.media[md.ID] = md; return nil }
func (m *memStore) GetMedia(_ context.Context, id string) (Media, error) {
	if md, ok := m.media[id]; ok {
		return md, nil
	}
	return Media{}, ErrNotFound
}

type fakeTransfers struct {
	sent map[string]string // key -> transfer id
	err  error
}

func (f *fakeTransfers) Send(_ context.Context, approver, rec string, amt int64, _, key string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if id, ok := f.sent[key]; ok {
		return id, nil
	}
	f.sent[key] = "tr-" + key
	return f.sent[key], nil
}

type capturePub struct{ got [][]string }

func (c *capturePub) Publish(_ context.Context, to []string, _ Message) error {
	c.got = append(c.got, to)
	return nil
}

func newSvc() (*Service, *memStore, *fakeTransfers, *capturePub) {
	st, tr, pub := newMem(), &fakeTransfers{sent: map[string]string{}}, &capturePub{}
	return &Service{Store: st, Transfers: tr, Scanner: SimulatedScanner{}, Publisher: pub, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, st, tr, pub
}

func thread(t *testing.T, s *Service) Thread {
	t.Helper()
	th, err := s.CreateThread(context.Background(), "amira", []string{"yonas"})
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func TestCreateThread_Validation(t *testing.T) {
	s, _, _, _ := newSvc()
	ctx := context.Background()
	if _, err := s.CreateThread(ctx, "a", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("alone: %v", err)
	}
	if _, err := s.CreateThread(ctx, "a", []string{"a", " "}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty member: %v", err)
	}
	many := make([]string, MaxMembers)
	for i := range many {
		many[i] = "u" + strings.Repeat("x", i+1)
	}
	if _, err := s.CreateThread(ctx, "a", many); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too many: %v", err)
	}
}

func TestSend_OnlyMembersAndIdempotentAndPublishesToOthers(t *testing.T) {
	s, st, _, pub := newSvc()
	th := thread(t, s)
	ctx := context.Background()
	if _, err := s.Send(ctx, "mallory", th.ID, "k", "hi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	a, err := s.Send(ctx, "amira", th.ID, "k1", " selam ")
	if err != nil || a.Body != "selam" {
		t.Fatalf("%+v %v", a, err)
	}
	b, _ := s.Send(ctx, "amira", th.ID, "k1", "selam")
	if a.Seq != b.Seq || len(st.msgs) != 1 || len(pub.got) != 1 || pub.got[0][0] != "yonas" {
		t.Fatalf("retry: seq %d/%d msgs %d pub %v", a.Seq, b.Seq, len(st.msgs), pub.got)
	}
	if _, err := s.Send(ctx, "amira", th.ID, "k1", "something else"); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("key reuse: %v", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", MaxText+1)} {
		if _, err := s.Send(ctx, "amira", th.ID, "k2", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%d chars accepted", len(bad))
		}
	}
}

func request(t *testing.T, s *Service, th Thread) Message {
	t.Helper()
	m, err := s.RequestMoney(context.Background(), "amira", th.ID, "rq", 5000, "EUR", "rent")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The done-when: approving a request creates the transfer, once, and the
// request and the thread show it.
func TestRespond_ApproveCreatesOneTransfer(t *testing.T) {
	s, st, tr, _ := newSvc()
	th := thread(t, s)
	req := request(t, s, th)
	ctx := context.Background()
	for i := 0; i < 3; i++ { // three taps
		got, err := s.Respond(ctx, "yonas", req.ID, true, "rec-1", "")
		if err != nil || got.Status != Approved || got.TransferID == "" {
			t.Fatalf("tap %d: %+v %v", i, got, err)
		}
	}
	if len(tr.sent) != 1 {
		t.Fatalf("transfers = %d, want 1", len(tr.sent))
	}
	cards := 0
	for _, m := range st.msgs {
		if m.Kind == TransferCard {
			cards++
		}
	}
	if cards != 1 {
		t.Fatalf("transfer cards = %d", cards)
	}
}

func TestRespond_Rules(t *testing.T) {
	s, _, _, _ := newSvc()
	th := thread(t, s)
	req := request(t, s, th)
	ctx := context.Background()
	if _, err := s.Respond(ctx, "amira", req.ID, true, "r", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("self-approval: %v", err)
	}
	if _, err := s.Respond(ctx, "mallory", req.ID, true, "r", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	if _, err := s.Respond(ctx, "yonas", req.ID, true, " ", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no recipient: %v", err)
	}
	if got, err := s.Respond(ctx, "yonas", req.ID, false, "", "not now"); err != nil || got.Status != Declined {
		t.Fatalf("decline: %+v %v", got, err)
	}
	if _, err := s.Respond(ctx, "yonas", req.ID, true, "r", ""); !errors.Is(err, ErrAlreadyDecided) {
		t.Fatalf("approve after decline: %v", err)
	}
	if _, err := s.Respond(ctx, "yonas", "not-a-uuid", true, "r", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("made-up id: %v", err)
	}
}

func TestRespond_RefusedTransferReopensTheRequest(t *testing.T) {
	s, st, tr, _ := newSvc()
	th := thread(t, s)
	req := request(t, s, th)
	tr.err = Refused{Reason: "there is not enough money in your wallet"}
	if _, err := s.Respond(context.Background(), "yonas", req.ID, true, "r", ""); err == nil {
		t.Fatal("refusal swallowed")
	}
	if got, _ := st.Message(context.Background(), req.ID); got.Status != Pending {
		t.Fatalf("request left %s", got.Status)
	}
	tr.err = nil
	if got, err := s.Respond(context.Background(), "yonas", req.ID, true, "r", ""); err != nil || got.Status != Approved {
		t.Fatalf("second try: %+v %v", got, err)
	}
}

// An unknown failure after the approval was reserved: only the same person can
// finish it, with the same transfer key, never a second transfer.
func TestRespond_InterruptedApprovalIsFinishedByTheSamePerson(t *testing.T) {
	s, st, tr, _ := newSvc()
	th, _ := s.CreateThread(context.Background(), "amira", []string{"yonas", "bekele"})
	req := request(t, s, th)
	tr.err = errors.New("unavailable")
	if _, err := s.Respond(context.Background(), "yonas", req.ID, true, "r", ""); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := st.Message(context.Background(), req.ID); got.Status != Approved || got.TransferID != "" {
		t.Fatalf("%+v", got)
	}
	if _, err := s.Respond(context.Background(), "bekele", req.ID, true, "r", ""); !errors.Is(err, ErrAlreadyDecided) {
		t.Fatalf("someone else finished it: %v", err)
	}
	if _, err := s.Respond(context.Background(), "bekele", req.ID, false, "", "no"); !errors.Is(err, ErrAlreadyDecided) {
		t.Fatalf("someone declined an approved request: %v", err)
	}
	tr.err = nil
	got, err := s.Respond(context.Background(), "yonas", req.ID, true, "r", "")
	if err != nil || got.TransferID == "" || len(tr.sent) != 1 {
		t.Fatalf("%+v %v sent=%d", got, err, len(tr.sent))
	}
}

func TestRequestMoney_Validation(t *testing.T) {
	s, _, _, _ := newSvc()
	th := thread(t, s)
	ctx := context.Background()
	for name, f := range map[string]func() (Message, error){
		"zero":      func() (Message, error) { return s.RequestMoney(ctx, "amira", th.ID, "k", 0, "EUR", "") },
		"too large": func() (Message, error) { return s.RequestMoney(ctx, "amira", th.ID, "k", MaxRequestEUR+1, "EUR", "") },
		"not euro":  func() (Message, error) { return s.RequestMoney(ctx, "amira", th.ID, "k", 100, "USD", "") },
		"no key":    func() (Message, error) { return s.RequestMoney(ctx, "amira", th.ID, "", 100, "EUR", "") },
		"long note": func() (Message, error) {
			return s.RequestMoney(ctx, "amira", th.ID, "k", 100, "EUR", strings.Repeat("x", 101))
		},
	} {
		if _, err := f(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}

func TestUpload_ScannedAndMemberOnly(t *testing.T) {
	s, st, _, _ := newSvc()
	th := thread(t, s)
	ctx := context.Background()
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("data")...)
	m, err := s.Upload(ctx, "amira", th.ID, "u1", BillPhoto, "image/jpeg", "bill.jpg", jpeg)
	if err != nil || m.MediaID == "" || m.Kind != BillPhoto {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := s.Media(ctx, "yonas", m.MediaID); err != nil {
		t.Fatalf("member cannot read: %v", err)
	}
	if _, err := s.Media(ctx, "mallory", m.MediaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider read the bill: %v", err)
	}
	n := len(st.media)
	bad := map[string][]byte{
		"image/jpeg": []byte("not a jpeg"), "application/pdf": []byte("%PDF"), "image/png": append([]byte{0x89, 'P', 'N', 'G'}, eicar...),
	}
	for ct, data := range bad {
		if _, err := s.Upload(ctx, "amira", th.ID, "u-"+ct, BillPhoto, ct, "x", data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s accepted: %v", ct, err)
		}
	}
	if len(st.media) != n {
		t.Fatal("a rejected file was stored")
	}
	if _, err := s.Upload(ctx, "amira", th.ID, "big", VoiceNote, "audio/mp4", "v", make([]byte, MaxMediaBytes+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversize: %v", err)
	}
}
