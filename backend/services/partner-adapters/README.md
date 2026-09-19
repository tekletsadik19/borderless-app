# partner-adapters

**Status: not yet implemented.** Scaffolding only.

## Purpose

Owns every partner integration (SEPA, cards, telebirr, M-Pesa, Kacha, Yaya, KYC vendor, Ethiopian bank) behind the PayoutAdapter/PayInAdapter/IdentityVerificationPort/BillerAdapter interfaces and the adapter registry. No other service imports a partner SDK directly.

## Owns

adapter_registry, partner_credentials

## Building this service

Copy `backend/services/service-template` (see its README) as the
starting point: structured logging, config, `/healthz`, graceful
shutdown, idempotency and outbox usage are all expected from day one,
not bolted on later.

See `docs/architecture/ARCHITECTURE.md` for this service's role in the
full platform and the phased build order it lands in.
