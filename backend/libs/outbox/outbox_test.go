package outbox

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu      sync.Mutex
	pending []Event
	calls   int
}

func (s *fakeStore) Claim(ctx context.Context, limit int, publish func(context.Context, []Event) error) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	n := min(limit, len(s.pending))
	if n == 0 {
		return 0, nil
	}
	batch := append([]Event(nil), s.pending[:n]...)
	if err := publish(ctx, batch); err != nil {
		return 0, err
	}
	s.pending = s.pending[n:]
	return n, nil
}

func (s *fakeStore) OldestUnpublished(context.Context) (time.Duration, error) { return 0, nil }

type fakePublisher struct {
	mu       sync.Mutex
	got      []Event
	failNext int
}

func (p *fakePublisher) Publish(_ context.Context, events []Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failNext > 0 {
		p.failNext--
		return errors.New("broker unavailable")
	}
	p.got = append(p.got, events...)
	return nil
}

func events(n int) []Event {
	out := make([]Event, n)
	for i := range out {
		out[i] = Event{ID: string(rune('a' + i)), AggregateType: "transfer", AggregateID: "t1", EventType: "X"}
	}
	return out
}

func TestPollOnce_FailedPublishLeavesEventsForTheNextPoll(t *testing.T) {
	store := &fakeStore{pending: events(3)}
	pub := &fakePublisher{failNext: 1}
	r := &Relay{Store: store, Publisher: pub, BatchSize: 10}

	if _, err := r.PollOnce(context.Background()); err == nil {
		t.Fatal("want the broker error")
	}
	if len(store.pending) != 3 {
		t.Fatalf("pending = %d after a failed publish, want 3", len(store.pending))
	}
	n, err := r.PollOnce(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("second poll = %d, %v; want 3, nil", n, err)
	}
	for i, e := range pub.got {
		if e.ID != events(3)[i].ID {
			t.Fatalf("published out of order: %v", pub.got)
		}
	}
}

func TestRun_DrainsABacklogAndStopsOnCancel(t *testing.T) {
	store := &fakeStore{pending: events(25)}
	pub := &fakePublisher{failNext: 2}
	r := &Relay{Store: store, Publisher: pub, BatchSize: 10, Interval: time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	deadline := time.After(5 * time.Second)
	for {
		pub.mu.Lock()
		n := len(pub.got)
		pub.mu.Unlock()
		if n == 25 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("published %d of 25", n)
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run returned %v on cancel", err)
	}
}

func TestTopicFor(t *testing.T) {
	if got := TopicFor("ledger_transaction"); got != "borderless.ledger-transaction.v1" {
		t.Fatalf("TopicFor = %q", got)
	}
}

func TestRecord_KeysByAggregateAndCarriesHeaders(t *testing.T) {
	r := Record(Event{ID: "e1", AggregateType: "transfer", AggregateID: "t1", EventType: "TransferCompleted",
		Payload: []byte{1}, Headers: map[string]string{"simulated": "true"}}, "topic")
	if string(r.Key) != "t1" || r.Topic != "topic" {
		t.Fatalf("key/topic = %q/%q", r.Key, r.Topic)
	}
	want := map[string]string{HeaderEventID: "e1", HeaderEventType: "TransferCompleted", HeaderAggregateType: "transfer", "simulated": "true"}
	got := map[string]string{}
	for _, h := range r.Headers {
		got[h.Key] = string(h.Value)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("header %s = %q, want %q", k, got[k], v)
		}
	}
}
