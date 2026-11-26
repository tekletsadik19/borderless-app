package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Envelope header names, as written by libs/outbox.
const (
	headerEventID       = "event_id"
	headerEventType     = "event_type"
	headerAggregateType = "aggregate_type"
	headerSimulated     = "simulated"

	// Added to a dead-lettered record.
	HeaderDLQError    = "dlq_error"
	HeaderDLQAttempts = "dlq_attempts"
)

// Message is one event as a consumer sees it.
type Message struct {
	EventID       string
	EventType     string // proto full name, e.g. "borderless.events.v1.TransferStatusChanged"
	AggregateType string
	AggregateID   string // the record key
	Simulated     bool
	Payload       []byte
	Headers       map[string]string
	Topic         string
	Partition     int32
	Offset        int64
}

// FromRecord decodes a record published by libs/outbox.
func FromRecord(r *kgo.Record) Message {
	m := Message{
		AggregateID: string(r.Key),
		Payload:     r.Value,
		Headers:     map[string]string{},
		Topic:       r.Topic,
		Partition:   r.Partition,
		Offset:      r.Offset,
	}
	for _, h := range r.Headers {
		v := string(h.Value)
		switch h.Key {
		case headerEventID:
			m.EventID = v
		case headerEventType:
			m.EventType = v
		case headerAggregateType:
			m.AggregateType = v
		case headerSimulated:
			m.Simulated = v == "true"
		}
		m.Headers[h.Key] = v
	}
	return m
}

// ErrPermanent marks a handler error that retrying cannot fix (for
// example an undecodable payload); the message goes straight to the
// dead-letter topic. Wrap it: fmt.Errorf("...: %w", inbox.ErrPermanent).
var ErrPermanent = errors.New("permanent failure")

// Handler handles one message. It must be idempotent — use Process.
type Handler func(ctx context.Context, m Message) error

// DLQTopic is where a topic's dead-lettered messages go.
func DLQTopic(topic string) string { return topic + ".dlq" }

// Consumer runs a consumer group over Topics, one message at a time per
// fetch batch, committing offsets only after each batch is handled or
// dead-lettered. Messages within a partition are handled in order.
type Consumer struct {
	Client      *kgo.Client // built with NewClient
	Handle      Handler
	MaxAttempts int           // per message before dead-lettering; default 5
	Backoff     time.Duration // first retry delay, doubled each time; default 200ms
	Logger      *slog.Logger  // optional
	// Metrics is optional; DeadLettered is called for each parked message.
	Metrics interface {
		Handled(m Message, duplicate bool)
		DeadLettered(m Message, err error)
	}
}

// NewClient builds a consumer-group client with auto-commit disabled
// (Consumer commits explicitly) that starts new groups at the earliest
// offset, so a new consumer processes history rather than skipping it.
func NewClient(brokers []string, group string, topics []string, opts ...kgo.Opt) (*kgo.Client, error) {
	base := []kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		kgo.DisableAutoCommit(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.AllowAutoTopicCreation(),
	}
	return kgo.NewClient(append(base, opts...)...)
}

// Run consumes until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	for {
		fetches := c.Client.PollFetches(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if fetches.IsClientClosed() {
			return errors.New("inbox: client closed")
		}
		fetches.EachError(func(topic string, p int32, err error) {
			c.log().Warn("inbox: fetch error", "topic", topic, "partition", p, "error", err)
		})

		var done []*kgo.Record
		stopped := false
		fetches.EachRecord(func(r *kgo.Record) {
			if stopped {
				return
			}
			if err := c.handleOne(ctx, r); err != nil {
				stopped = true // ctx cancelled mid-retry: leave the rest uncommitted
				return
			}
			done = append(done, r)
		})
		if len(done) > 0 {
			if err := c.Client.CommitRecords(ctx, done...); err != nil && ctx.Err() == nil {
				c.log().Warn("inbox: commit failed; messages will be redelivered", "error", err)
			}
		}
		if stopped {
			return nil
		}
	}
}

// handleOne retries Handle until it succeeds, dead-letters the message
// after MaxAttempts (or at once on ErrPermanent), and only returns an
// error if ctx is cancelled first.
func (c *Consumer) handleOne(ctx context.Context, r *kgo.Record) error {
	m := FromRecord(r)
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 5
	}
	delay := c.Backoff
	if delay <= 0 {
		delay = 200 * time.Millisecond
	}

	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err = c.Handle(ctx, m); err == nil {
			if c.Metrics != nil {
				c.Metrics.Handled(m, false)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrPermanent) {
			break
		}
		c.log().Warn("inbox: handler failed", "event_id", m.EventID, "event_type", m.EventType, "attempt", attempt, "error", err)
		if attempt < attempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
			delay *= 2
		}
	}
	return c.deadLetter(ctx, r, m, err, attempts)
}

func (c *Consumer) deadLetter(ctx context.Context, r *kgo.Record, m Message, cause error, attempts int) error {
	dlq := &kgo.Record{
		Topic:   DLQTopic(r.Topic),
		Key:     r.Key,
		Value:   r.Value,
		Headers: append(append([]kgo.RecordHeader(nil), r.Headers...),
			kgo.RecordHeader{Key: HeaderDLQError, Value: []byte(cause.Error())},
			kgo.RecordHeader{Key: HeaderDLQAttempts, Value: []byte(fmt.Sprint(attempts))}),
	}
	// Keep trying to park it: committing past a message that is neither
	// handled nor parked would lose it.
	delay := time.Second
	for {
		err := c.Client.ProduceSync(ctx, dlq).FirstErr()
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.log().Error("inbox: dead-letter publish failed, retrying", "event_id", m.EventID, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
	c.log().Error("inbox: message dead-lettered", "event_id", m.EventID, "event_type", m.EventType, "topic", dlq.Topic, "error", cause)
	if c.Metrics != nil {
		c.Metrics.DeadLettered(m, cause)
	}
	return nil
}

func (c *Consumer) log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}
