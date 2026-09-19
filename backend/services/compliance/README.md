# compliance

**Status: not yet implemented.** Scaffolding only.

## Purpose

AML/KYC rule engine: amount thresholds, velocity checks, holds. Produces plain-language review states consumed by the mobile tracker.

## Owns

compliance_flags, holds

## Building this service

Copy `backend/services/service-template` (see its README) as the
starting point: structured logging, config, `/healthz`, graceful
shutdown, idempotency and outbox usage are all expected from day one,
not bolted on later.

See `docs/architecture/ARCHITECTURE.md` for this service's role in the
full platform and the phased build order it lands in.
