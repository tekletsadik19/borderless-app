# billpay

**Status: not yet implemented.** Scaffolding only.

## Purpose

School fees, medical bills, utilities/airtime, gift vouchers paid directly to billers via BillerAdapter.

## Owns

billers, bill_payments

## Building this service

Copy `backend/services/service-template` (see its README) as the
starting point: structured logging, config, `/healthz`, graceful
shutdown, idempotency and outbox usage are all expected from day one,
not bolted on later.

See `docs/architecture/ARCHITECTURE.md` for this service's role in the
full platform and the phased build order it lands in.
