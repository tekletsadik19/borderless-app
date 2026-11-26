package inbox

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/borderless/backend/libs/outbox"
)

const topic = "borderless.transfer.v1"

func cluster(t *testing.T) []string {
	t.Helper()
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, topic, DLQTopic(topic)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c.ListenAddrs()
}

func publish(t *testing.T, brokers []string, events ...outbox.Event) {
	t.Helper()
	p, err := outbox.NewKafkaPublisher(brokers[0])
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Publish(context.Background(), events); err != nil {
		t.Fatal(err)
	}
}

func event(id, aggregate, typ string) outbox.Event {
	return outbox.Event{ID: id, AggregateType: "transfer", AggregateID: aggregate, EventType: typ,
		Payload: []byte(typ), Headers: map[string]string{"simulated": "true"}}
}

// recorder dedupes on event ID the way Process does, in memory.
type recorder struct {
	mu   sync.Mutex
	seen map[string]int
	got  []Message
}

func (r *recorder) handle(_ context.Context, m Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]int{}
	}
	r.seen[m.EventID]++
	if r.seen[m.EventID] == 1 {
		r.got = append(r.got, m)
	}
	return nil
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func runConsumer(t *testing.T, brokers []string, group string, h Handler) (stop func()) {
	t.Helper()
	cl, err := NewClient(brokers, group, []string{topic})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Consumer{Client: cl, Handle: h, MaxAttempts: 3, Backoff: time.Millisecond}
	done := make(chan struct{})
	go func() { _ = c.Run(ctx); close(done) }()
	return func() { cancel(); <-done; cl.Close() }
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestConsumer_DecodesEnvelopeAndKeepsPerAggregateOrder(t *testing.T) {
	brokers := cluster(t)
	publish(t, brokers,
		event("00000000-0000-0000-0000-000000000001", "t1", "Reserved"),
		event("00000000-0000-0000-0000-000000000002", "t1", "PaidIn"),
		event("00000000-0000-0000-0000-000000000003", "t1", "Completed"),
		event("00000000-0000-0000-0000-000000000003", "t1", "Completed"), // redelivery
	)
	rec := &recorder{}
	stop := runConsumer(t, brokers, "g1", rec.handle)
	defer stop()
	waitFor(t, "3 distinct events", func() bool { return rec.count() == 3 })

	m := rec.got[0]
	if m.AggregateID != "t1" || m.AggregateType != "transfer" || !m.Simulated || m.EventType != "Reserved" {
		t.Fatalf("envelope = %+v", m)
	}
	for i, want := range []string{"Reserved", "PaidIn", "Completed"} {
		if rec.got[i].EventType != want {
			t.Fatalf("order: got[%d] = %s, want %s", i, rec.got[i].EventType, want)
		}
	}
}

func TestConsumer_CommitsSoARestartDoesNotReprocess(t *testing.T) {
	brokers := cluster(t)
	publish(t, brokers, event("00000000-0000-0000-0000-000000000001", "t1", "A"))
	first := &recorder{}
	stop := runConsumer(t, brokers, "g2", first.handle)
	waitFor(t, "first delivery", func() bool { return first.count() == 1 })
	time.Sleep(100 * time.Millisecond) // let the commit land
	stop()

	publish(t, brokers, event("00000000-0000-0000-0000-000000000002", "t1", "B"))
	second := &recorder{}
	stop = runConsumer(t, brokers, "g2", second.handle)
	defer stop()
	waitFor(t, "second delivery", func() bool { return second.count() >= 1 })
	time.Sleep(200 * time.Millisecond)
	if second.count() != 1 || second.got[0].EventType != "B" {
		t.Fatalf("after restart got %+v, want only B", second.got)
	}
}

func TestConsumer_DeadLettersAPoisonMessageAndMovesOn(t *testing.T) {
	brokers := cluster(t)
	publish(t, brokers,
		event("00000000-0000-0000-0000-000000000001", "t1", "Poison"),
		event("00000000-0000-0000-0000-000000000002", "t1", "Fine"),
	)
	var attempts sync.Map
	rec := &recorder{}
	stop := runConsumer(t, brokers, "g3", func(ctx context.Context, m Message) error {
		n, _ := attempts.LoadOrStore(m.EventID, new(int))
		*(n.(*int))++
		if m.EventType == "Poison" {
			return errors.New("cannot handle")
		}
		return rec.handle(ctx, m)
	})
	defer stop()
	waitFor(t, "the next message after the poison one", func() bool { return rec.count() == 1 })

	n, _ := attempts.Load("00000000-0000-0000-0000-000000000001")
	if got := *(n.(*int)); got != 3 {
		t.Fatalf("poison attempts = %d, want MaxAttempts (3)", got)
	}

	dlq := readOne(t, brokers, DLQTopic(topic))
	m := FromRecord(dlq)
	if m.EventType != "Poison" || m.Headers[HeaderDLQError] != "cannot handle" || m.Headers[HeaderDLQAttempts] != "3" {
		t.Fatalf("dlq record = %+v", m)
	}
}

func TestConsumer_PermanentErrorSkipsRetries(t *testing.T) {
	brokers := cluster(t)
	publish(t, brokers, event("00000000-0000-0000-0000-000000000001", "t1", "Garbled"))
	calls := 0
	var mu sync.Mutex
	stop := runConsumer(t, brokers, "g4", func(context.Context, Message) error {
		mu.Lock()
		calls++
		mu.Unlock()
		return fmt.Errorf("decode: %w", ErrPermanent)
	})
	defer stop()
	readOne(t, brokers, DLQTopic(topic))
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func readOne(t *testing.T, brokers []string, topic string) *kgo.Record {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		f := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			t.Fatalf("no record on %s", topic)
		}
		if recs := f.Records(); len(recs) > 0 {
			return recs[0]
		}
	}
}
