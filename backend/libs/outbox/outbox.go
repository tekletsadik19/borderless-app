// Package outbox implements the transactional outbox pattern: a
// service writes a domain event to its outbox table in the same
// database transaction as the business write it describes, and a Relay
// publishes outbox rows to Kafka afterwards. This is what makes the
// "nothing lost" event guarantee hold — every event-publishing service
// must use this package rather than publishing to Kafka directly from
// request-handling code.
//
// Delivery is at-least-once: a relay that crashes after publishing but
// before marking rows published sends them again on restart. Consumers
// must therefore be idempotent on Event.ID.
//
// Ordering: events are keyed by AggregateID, so every event of one
// aggregate lands on the same partition. Only one relay per outbox
// table publishes at a time (PgStore takes a transaction-scoped
// advisory lock), and a batch is published in insertion order, so
// per-aggregate order is preserved even with several replicas running.
//
// See docs/architecture/ARCHITECTURE.md "API contracts" and
// docs/architecture/adr/0001-event-backbone.md.
package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Event is a row in a service's outbox table.
type Event struct {
	ID            string            // UUIDv7, or a deterministic UUID when the write may be retried
	AggregateType string            // e.g. "transfer", "ledger_transaction"; selects the topic
	AggregateID   string            // partition key; all events of one aggregate stay in order
	EventType     string            // e.g. "TransferCompleted"
	Payload       []byte            // serialized proto message
	Headers       map[string]string // trace context, simulated flag, schema version, ...
	CreatedAt     time.Time
	PublishedAt   *time.Time
}

// Store is the outbox table as the Relay sees it.
type Store interface {
	// Claim locks up to limit unpublished events, oldest first, and calls
	// publish with them. When publish returns nil the events are marked
	// published in the same transaction; otherwise nothing changes and
	// the events are offered again on the next call. It returns how many
	// events were published. Claim returns (0, nil) without calling
	// publish when another relay currently holds the table.
	Claim(ctx context.Context, limit int, publish func(context.Context, []Event) error) (int, error)

	// OldestUnpublished returns the age of the oldest unpublished event,
	// or zero when everything is published. It drives the lag alert.
	OldestUnpublished(ctx context.Context) (time.Duration, error)
}

// Publisher sends a batch of events to the message bus (Kafka in
// production, Redpanda locally). It returns nil only once every event in
// the batch is durably acknowledged.
type Publisher interface {
	Publish(ctx context.Context, events []Event) error
}

// Metrics receives the relay's measurements. A nil Metrics is fine.
type Metrics interface {
	Published(n int)
	PublishFailed(err error)
	Lag(age time.Duration)
}

// Relay moves events from a Store to a Publisher. Every service that
// publishes events runs one per outbox table, on every replica.
type Relay struct {
	Store     Store
	Publisher Publisher
	BatchSize int           // default 100
	Interval  time.Duration // idle poll interval, default 500ms
	Logger    *slog.Logger  // optional
	Metrics   Metrics       // optional
}

// PollOnce publishes at most one batch and reports how many events it
// published.
func (r *Relay) PollOnce(ctx context.Context) (int, error) {
	batch := r.BatchSize
	if batch <= 0 {
		batch = 100
	}
	n, err := r.Store.Claim(ctx, batch, r.Publisher.Publish)
	if err != nil {
		if r.Metrics != nil {
			r.Metrics.PublishFailed(err)
		}
		return 0, err
	}
	if r.Metrics != nil && n > 0 {
		r.Metrics.Published(n)
	}
	return n, nil
}

// Run polls until ctx is cancelled. A full batch is followed immediately
// by another poll so a backlog (for example after a broker outage)
// drains as fast as the broker accepts it; otherwise it waits Interval.
// Errors are logged and retried with capped exponential backoff, never
// returned: the outbox is the buffer, so the relay just keeps trying.
func (r *Relay) Run(ctx context.Context) error {
	interval := r.Interval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	batch := r.BatchSize
	if batch <= 0 {
		batch = 100
	}
	backoff := interval
	const maxBackoff = 30 * time.Second
	lagEvery := time.NewTicker(15 * time.Second)
	defer lagEvery.Stop()

	for {
		n, err := r.PollOnce(ctx)
		wait := interval
		switch {
		case errors.Is(err, context.Canceled) || ctx.Err() != nil:
			return nil
		case err != nil:
			if r.Logger != nil {
				r.Logger.Warn("outbox relay: publish failed, will retry", "error", err, "retry_in", backoff)
			}
			wait = backoff
			backoff = min(backoff*2, maxBackoff)
		case n >= batch:
			backoff = interval
			wait = 0
		default:
			backoff = interval
		}

		select {
		case <-ctx.Done():
			return nil
		case <-lagEvery.C:
			r.reportLag(ctx)
		case <-time.After(wait):
		}
	}
}

func (r *Relay) reportLag(ctx context.Context) {
	if r.Metrics == nil {
		return
	}
	age, err := r.Store.OldestUnpublished(ctx)
	if err != nil {
		if r.Logger != nil {
			r.Logger.Warn("outbox relay: lag check failed", "error", err)
		}
		return
	}
	r.Metrics.Lag(age)
}
