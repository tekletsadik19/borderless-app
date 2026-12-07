package postgres

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/borderless/backend/libs/pgaccess/pgaccesstest"
	"github.com/borderless/backend/services/chat/internal/chat"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("CHAT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CHAT_TEST_DATABASE_URL not set — skipping Postgres integration test")
	}
	pool, err := NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(pool); err != nil {
		t.Fatal(err)
	}
	return pgaccesstest.AsRuntimeRole(t, pool, dsn, MutableTables)
}

func newThread(t *testing.T, s *Store) (chat.Thread, string, string) {
	t.Helper()
	a, b := "a-"+uuid.NewString(), "b-"+uuid.NewString()
	th, created, err := s.CreateThread(context.Background(), uuid.NewString(), []string{a, b}, a+"|"+b)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	return th, a, b
}

func TestDirectThreadIsCreatedOnce(t *testing.T) {
	s := &Store{Pool: testPool(t)}
	th, a, b := newThread(t, s)
	again, created, err := s.CreateThread(context.Background(), uuid.NewString(), []string{a, b}, a+"|"+b)
	if err != nil || created || again.ID != th.ID || len(again.Members) != 2 {
		t.Fatalf("%v %v %+v", created, err, again)
	}
}

// Concurrent senders get dense, unique, ordered seqs; a retried key adds nothing and burns no seq.
func TestSeqIsDenseUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	s := &Store{Pool: testPool(t)}
	th, a, b := newThread(t, s)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sender := a
			if i%2 == 1 {
				sender = b
			}
			m := chat.Message{ID: uuid.NewString(), ThreadID: th.ID, SenderID: sender, Key: uuid.NewString(), Kind: chat.Text, Body: "hi"}
			if _, _, err := s.AddMessage(ctx, m); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	dup := chat.Message{ID: uuid.NewString(), ThreadID: th.ID, SenderID: a, Key: "same", Kind: chat.Text, Body: "x"}
	first, created, _ := s.AddMessage(ctx, dup)
	dup.ID = uuid.NewString()
	second, created2, _ := s.AddMessage(ctx, dup)
	if !created || created2 || first.ID != second.ID {
		t.Fatalf("retry: %v %v", created, created2)
	}
	ms, err := s.Messages(ctx, th.ID, 0, 100)
	if err != nil || len(ms) != 21 {
		t.Fatalf("%d messages, %v", len(ms), err)
	}
	for i, m := range ms {
		if m.Seq != int64(i+1) {
			t.Fatalf("seq gap at %d: %d", i, m.Seq)
		}
	}
	got, _ := s.Thread(ctx, a, th.ID)
	if got.LastSeq != 21 {
		t.Fatalf("last_seq %d", got.LastSeq)
	}
	after, _ := s.Messages(ctx, th.ID, 20, 100)
	if len(after) != 1 || after[0].Seq != 21 {
		t.Fatalf("catch-up: %+v", after)
	}
}

func TestMembershipReadReceiptsAndDecisions(t *testing.T) {
	ctx := context.Background()
	s := &Store{Pool: testPool(t)}
	th, a, b := newThread(t, s)
	if _, err := s.Thread(ctx, "outsider", th.ID); err != chat.ErrNotFound {
		t.Fatalf("outsider saw the thread: %v", err)
	}
	req := chat.Message{ID: uuid.NewString(), ThreadID: th.ID, SenderID: a, Key: "r", Kind: chat.MoneyRequest, AmountMinor: 5000, Currency: "EUR", Status: chat.Pending}
	stored, _, _ := s.AddMessage(ctx, req)
	_ = s.MarkRead(ctx, th.ID, b, 99) // beyond the end: capped
	_ = s.MarkRead(ctx, th.ID, b, 0)  // backwards: ignored
	if rs, _ := s.ReadSeqs(ctx, th.ID); rs[b] != stored.Seq || rs[a] != 0 {
		t.Fatalf("read seqs %v (last %d)", rs, stored.Seq)
	}
	if ok, _ := s.Decide(ctx, stored.ID, chat.Pending, chat.Approved, b, ""); !ok {
		t.Fatal("first decision refused")
	}
	if ok, _ := s.Decide(ctx, stored.ID, chat.Pending, chat.Declined, a, "x"); ok {
		t.Fatal("a second decision won")
	}
	_ = s.SetTransfer(ctx, stored.ID, "tr-1")
	got, _ := s.Message(ctx, stored.ID)
	if got.Status != chat.Approved || got.DecidedBy != b || got.TransferID != "tr-1" {
		t.Fatalf("%+v", got)
	}
}

func TestMediaRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := &Store{Pool: testPool(t)}
	th, a, _ := newThread(t, s)
	m := chat.Media{ID: uuid.NewString(), ThreadID: th.ID, UploaderID: a, Kind: chat.BillPhoto, ContentType: "image/png", SHA256: "x", Data: []byte{1, 2, 3}}
	if err := s.SaveMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetMedia(ctx, m.ID)
	if err != nil || string(got.Data) != "\x01\x02\x03" || got.ThreadID != th.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.GetMedia(ctx, uuid.NewString()); err != chat.ErrNotFound {
		t.Fatalf("%v", err)
	}
}
