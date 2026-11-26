package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema is the outbox table every publishing service adds to its own
// migrations (copy it into a NNNN_outbox.up.sql; the table name must
// match PgStore.Table). The trigger keeps rows append-only except for
// stamping published_at once, and the runtime role needs UPDATE on the
// table — list it in the service's pgaccess mutable tables.
const Schema = `
CREATE TABLE outbox (
    id             uuid        PRIMARY KEY,
    aggregate_type text        NOT NULL,
    aggregate_id   text        NOT NULL,
    event_type     text        NOT NULL,
    payload        bytea       NOT NULL,
    headers        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    published_at   timestamptz
);

CREATE INDEX outbox_unpublished ON outbox (created_at, id) WHERE published_at IS NULL;

CREATE FUNCTION outbox_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'outbox rows are never deleted';
    END IF;
    IF OLD.published_at IS NOT NULL
       OR NEW.published_at IS NULL
       OR (NEW.id, NEW.aggregate_type, NEW.aggregate_id, NEW.event_type, NEW.payload, NEW.headers, NEW.created_at)
          IS DISTINCT FROM
          (OLD.id, OLD.aggregate_type, OLD.aggregate_id, OLD.event_type, OLD.payload, OLD.headers, OLD.created_at) THEN
        RAISE EXCEPTION 'outbox rows are append-only; only published_at may be set, once';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER outbox_guard BEFORE UPDATE OR DELETE ON outbox
    FOR EACH ROW EXECUTE FUNCTION outbox_guard();
`

// SchemaDown reverses Schema.
const SchemaDown = `
DROP TABLE IF EXISTS outbox;
DROP FUNCTION IF EXISTS outbox_guard();
`

// Execer is satisfied by pgx.Tx, *pgx.Conn and *pgxpool.Pool, so Insert
// can join the caller's transaction — or, for a service whose only write
// is the event itself, run on the pool.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

var tableName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// PgStore is the Postgres outbox table.
type PgStore struct {
	Pool  *pgxpool.Pool
	Table string // default "outbox"
}

func (s *PgStore) table() string {
	if s.Table == "" {
		return "outbox"
	}
	if !tableName.MatchString(s.Table) {
		panic(fmt.Sprintf("outbox: invalid table name %q", s.Table))
	}
	return s.Table
}

// Insert writes e as part of the caller's transaction. Re-inserting an
// event with the same ID is a no-op, so a retried write (a Temporal
// activity, a client retry) with a deterministic ID records it once.
func Insert(ctx context.Context, db Execer, e Event) error {
	return (&PgStore{}).Insert(ctx, db, e)
}

// Insert writes e into s.Table as part of the caller's transaction.
func (s *PgStore) Insert(ctx context.Context, db Execer, e Event) error {
	if e.ID == "" || e.AggregateType == "" || e.AggregateID == "" || e.EventType == "" {
		return errors.New("outbox: event needs ID, AggregateType, AggregateID and EventType")
	}
	headers := e.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	h, err := json.Marshal(headers)
	if err != nil {
		return fmt.Errorf("outbox: encode headers: %w", err)
	}
	payload := e.Payload
	if payload == nil {
		payload = []byte{}
	}
	_, err = db.Exec(ctx,
		`INSERT INTO `+s.table()+` (id, aggregate_type, aggregate_id, event_type, payload, headers)
		 VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (id) DO NOTHING`,
		e.ID, e.AggregateType, e.AggregateID, e.EventType, payload, h)
	if err != nil {
		return fmt.Errorf("outbox: insert %s %s: %w", e.EventType, e.ID, err)
	}
	return nil
}

// Claim implements Store. It takes a transaction-scoped advisory lock
// keyed on the table so a single relay publishes at a time, which keeps
// per-aggregate ordering across replicas; the others return immediately.
func (s *PgStore) Claim(ctx context.Context, limit int, publish func(context.Context, []Event) error) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var got bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext($1))`, "outbox:"+s.table()).Scan(&got); err != nil {
		return 0, err
	}
	if !got {
		return 0, nil
	}

	rows, err := tx.Query(ctx,
		`SELECT id::text, aggregate_type, aggregate_id, event_type, payload, headers, created_at
		   FROM `+s.table()+`
		  WHERE published_at IS NULL
		  ORDER BY created_at, id
		  LIMIT $1
		  FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return 0, err
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var e Event
		var h []byte
		if err := row.Scan(&e.ID, &e.AggregateType, &e.AggregateID, &e.EventType, &e.Payload, &h, &e.CreatedAt); err != nil {
			return e, err
		}
		if err := json.Unmarshal(h, &e.Headers); err != nil {
			return e, fmt.Errorf("outbox: decode headers of %s: %w", e.ID, err)
		}
		return e, nil
	})
	if err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}

	if err := publish(ctx, events); err != nil {
		return 0, err
	}

	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	if _, err := tx.Exec(ctx,
		`UPDATE `+s.table()+` SET published_at = clock_timestamp() WHERE id = ANY($1::uuid[])`, ids); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(events), nil
}

// OldestUnpublished implements Store.
func (s *PgStore) OldestUnpublished(ctx context.Context) (time.Duration, error) {
	var age *time.Duration
	err := s.Pool.QueryRow(ctx,
		`SELECT clock_timestamp() - min(created_at) FROM `+s.table()+` WHERE published_at IS NULL`).Scan(&age)
	if err != nil || age == nil {
		return 0, err
	}
	return *age, nil
}
