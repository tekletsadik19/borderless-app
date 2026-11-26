// Package inbox makes event consumers idempotent. The outbox relay
// delivers at least once, so every consumer sees some events twice; the
// inbox records each processed event ID in the same database transaction
// as the consumer's own writes, so a redelivered event is a no-op.
//
// Two layers:
//
//   - Process: the dedupe primitive, usable from any delivery mechanism.
//   - Consumer: a Kafka consumer-group loop that decodes the envelope
//     headers written by libs/outbox, retries a failing handler with
//     backoff, parks a message that keeps failing on a dead-letter topic,
//     and commits offsets only after a message is handled or parked.
//
// See docs/architecture/adr/0001-event-backbone.md.
package inbox

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema is the inbox table a consuming service adds to its migrations.
// It is append-only; the runtime role needs only INSERT and SELECT.
const Schema = `
CREATE TABLE inbox (
    consumer     text        NOT NULL,
    event_id     uuid        NOT NULL,
    event_type   text        NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (consumer, event_id)
);

CREATE FUNCTION inbox_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'inbox rows are append-only';
END;
$$;

CREATE TRIGGER inbox_guard BEFORE UPDATE OR DELETE ON inbox
    FOR EACH ROW EXECUTE FUNCTION inbox_guard();
`

// SchemaDown reverses Schema.
const SchemaDown = `
DROP TABLE IF EXISTS inbox;
DROP FUNCTION IF EXISTS inbox_guard();
`

var consumerName = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

// Process runs fn exactly once per (consumer, event ID): it inserts the
// inbox row and runs fn in one transaction and commits both together.
// If the event was already processed it returns duplicate=true without
// calling fn. If fn fails, nothing is recorded and the event can be
// retried.
func Process(ctx context.Context, pool *pgxpool.Pool, consumer string, m Message, fn func(ctx context.Context, tx pgx.Tx) error) (duplicate bool, err error) {
	if !consumerName.MatchString(consumer) {
		return false, fmt.Errorf("inbox: invalid consumer name %q", consumer)
	}
	if m.EventID == "" {
		return false, errors.New("inbox: message has no event ID")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`INSERT INTO inbox (consumer, event_id, event_type) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		consumer, m.EventID, m.EventType)
	if err != nil {
		return false, fmt.Errorf("inbox: record %s: %w", m.EventID, err)
	}
	if tag.RowsAffected() == 0 {
		return true, nil
	}
	if err := fn(ctx, tx); err != nil {
		return false, err
	}
	return false, tx.Commit(ctx)
}
