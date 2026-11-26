# ADR 0001: Event backbone — transactional outbox to Kafka

- Status: proposed — parked, broker choice reopened (see "Status note")
- Date: 2026-11-26
- Issue: #48

## Status note (2026-11-26)

Parked before merge. The outbox/inbox design below stands, but the
broker choice in Decision 4 is reopened: before launch, Managed Kafka's
fixed minimum capacity costs money at zero traffic, while Pub/Sub is
usage-billed, has a local emulator and supports per-key ordering, which
is all we need at our volume. The Kafka-specific code is confined to
`libs/outbox/kafka.go` and `libs/inbox/consumer.go`; switching means
replacing those two files, not the pattern. Resume this together with
the first real consumer (notifications #62 or audit #61) rather than as
infrastructure nobody reads yet.

## Context

Audit, notifications, reconciliation and transaction monitoring all react
to things that happen in other services. A service that writes to its
database and then publishes to a broker can lose the event (crash between
the two) or publish one for a write that rolled back. The architecture
plan already chose a transactional outbox and Kafka; `libs/outbox` only
held the interfaces, and no service published anything.

## Decision

1. **Outbox in each service's own database.** A service writes its event
   with `outbox.Insert` in the same transaction as its business write. The
   table (`outbox.Schema`) is append-only except for stamping
   `published_at` once. A service whose only write *is* the event (the
   transfers saga, whose state lives in Temporal) inserts on its pool with
   a deterministic event ID, so retried activities record it once.

2. **Polling relay, one active publisher per table.** `outbox.Relay` runs
   on every replica. `PgStore.Claim` takes a transaction-scoped advisory
   lock, so one relay publishes at a time and the others return
   immediately. Rows are claimed `FOR UPDATE SKIP LOCKED` in insertion
   order, published, and marked in the same transaction. Delivery is
   at-least-once; consumers dedupe on the event ID (#49).

3. **Kafka API, keyed by aggregate.** One topic per aggregate type
   (`borderless.<aggregate>.v1`), record key = aggregate ID, so all events
   of one transfer stay on one partition in order. franz-go with
   idempotent production and `acks=all`; the relay only marks rows
   published once the broker has acknowledged the batch.

4. **Production broker: Google Cloud Managed Service for Apache Kafka**
   (EU region, same as GKE). Locally: Redpanda (already in the Tilt loop
   and now in docker-compose).

## Why Kafka over Pub/Sub

Google's own guidance frames Pub/Sub as the simpler, serverless choice
and Managed Kafka as the choice for the Kafka API, portability and
high-throughput per-key ordering. We pick Managed Kafka because:

- the code and the local loop (Redpanda) speak the Kafka API; Pub/Sub
  would mean a second client and an emulator that behaves differently;
- per-key ordering is a correctness requirement for transfer state
  events, and Kafka partitions give it without ordering-key throughput
  caps;
- consumers can replay a topic from an offset, which reconciliation and
  new consumers (audit backfill) need.

Cost is capacity-based rather than per message; at our volumes the
smallest cluster is the floor. Revisit if that floor dominates the
infrastructure bill before launch.

## Not now

- **CDC (Debezium reading the WAL)** instead of polling: only if polling
  latency or database load becomes a measured problem.
- **Kafka transactions / exactly-once:** unnecessary with idempotent
  consumers, and they do not span our Postgres anyway.

## Consequences

- Each publishing service adds the outbox migration, lists `outbox` in its
  pgaccess mutable tables, and runs a Relay.
- Relay health is the age of the oldest unpublished row
  (`OldestUnpublished`), reported through `outbox.Metrics`; the alert is
  wired with the observability work (#52, #54).

## References

- [Transactional outbox in Go with Postgres](https://glukhov.org/app-architecture/integration-patterns/transactional-outbox-pattern-go/)
- [Outbox end to end: producer, relayer, consumer](https://dev.to/gabrielanhaia/outbox-pattern-in-postgres-end-to-end-producer-relayer-consumer-2k75)
- [Google Cloud: choose Pub/Sub or Managed Service for Apache Kafka](https://docs.cloud.google.com/pubsub/docs/choose-pubsub-kafka)
