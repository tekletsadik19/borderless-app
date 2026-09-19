// Package outbox implements the transactional outbox pattern: a
// service writes a domain event to the outbox table in the same
// database transaction as its business write, and a separate relay
// publishes outbox rows to Kafka. This is what makes the "nothing
// lost, nothing duplicated" event guarantee true — every event-
// publishing service must use this package rather than publishing to
// Kafka directly from request-handling code.
//
// See docs/architecture/ARCHITECTURE.md "API contracts".
package outbox

import (
	"context"
	"time"
)

// Event is a row written to a service's outbox table.
type Event struct {
	ID            string // UUIDv7, see backend/libs/idempotency
	AggregateType string // e.g. "transfer", "ledger_entry"
	AggregateID   string
	EventType     string // e.g. "TransferCompleted"
	Payload       []byte // serialized proto message
	CreatedAt     time.Time
	PublishedAt   *time.Time
}

// Store persists outbox events as part of a caller-managed transaction
// and lets the relay fetch and mark rows published. A Postgres-backed
// implementation lives alongside each service; this package defines
// only the shared contract so every service's relay behaves the same
// way.
type Store interface {
	// Insert writes an event row. Callers must run this inside the same
	// DB transaction as the business write it accompanies.
	Insert(ctx context.Context, tx Tx, event Event) error

	// FetchUnpublished returns up to limit unpublished events, oldest
	// first, for the relay to publish.
	FetchUnpublished(ctx context.Context, limit int) ([]Event, error)

	// MarkPublished records that an event was successfully published to
	// Kafka so the relay does not resend it.
	MarkPublished(ctx context.Context, eventID string, publishedAt time.Time) error
}

// Tx is a minimal transaction handle so this package does not depend on
// a specific SQL driver.
type Tx interface {
	Commit() error
	Rollback() error
}

// Publisher sends an event to the message bus (Kafka in production,
// Redpanda in local dev).
type Publisher interface {
	Publish(ctx context.Context, event Event) error
}

// Relay polls Store for unpublished events and publishes them via
// Publisher. Every service that publishes events runs one Relay.
type Relay struct {
	Store     Store
	Publisher Publisher
	BatchSize int
}

// PollOnce fetches one batch of unpublished events and publishes them,
// marking each as published on success. It is safe to call repeatedly
// on a ticker; partial failures leave unpublished rows for the next
// call, so publishing is at-least-once — consumers must be idempotent.
func (r *Relay) PollOnce(ctx context.Context) error {
	batchSize := r.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}

	events, err := r.Store.FetchUnpublished(ctx, batchSize)
	if err != nil {
		return err
	}

	for _, event := range events {
		if err := r.Publisher.Publish(ctx, event); err != nil {
			return err
		}
		if err := r.Store.MarkPublished(ctx, event.ID, time.Now().UTC()); err != nil {
			return err
		}
	}

	return nil
}
