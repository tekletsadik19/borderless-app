# chat

**Status: not yet implemented.** Scaffolding only.

## Purpose

Chat Pay: threads, typed message objects (TransferCard, MoneyRequest, BillPhoto, VoiceNote), family groups.

## Owns

threads, messages

## Building this service

Copy `backend/services/service-template` (see its README) as the
starting point: structured logging, config, `/healthz`, graceful
shutdown, idempotency and outbox usage are all expected from day one,
not bolted on later.

See `docs/architecture/ARCHITECTURE.md` for this service's role in the
full platform and the phased build order it lands in.
