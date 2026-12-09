# Partner demo: production-shaped sandbox

This runbook demonstrates the Borderless app and backend together without real
partner credentials or real customer data. It uses the same service contracts,
authentication, ledger, compliance checks, audit trail, idempotency keys and
partner-adapter boundary used by a production deployment. Only the external
partner calls are simulated.

## Start the sandbox

From the repository root:

```sh
docker compose -f backend/docker-compose.yml --profile savings up --build -d
docker compose -f backend/docker-compose.yml --profile savings ps
curl -fsS http://127.0.0.1:8081/healthz
```

The stack is bound to loopback only. Its local-only secrets and
`ALLOW_DEV_PII_KEY` setting must never be copied into staging or production.
The production manifests explicitly disable simulated partners.

The iOS app can be launched against the sandbox with these debug arguments:

```text
-AUTH_BASE_URL http://127.0.0.1:8081
-SAVINGS_BASE_URL http://127.0.0.1:8082
-WALLET_BASE_URL http://127.0.0.1:8083
-QUOTES_BASE_URL http://127.0.0.1:8084
-TRANSFERS_BASE_URL http://127.0.0.1:8085
-RECIPIENTS_BASE_URL http://127.0.0.1:8086
-KYC_BASE_URL http://127.0.0.1:8089
```

The app's live UI tests use the same endpoint map. In development, the OTP is
printed by `identity-auth` logs:

```sh
docker compose -f backend/docker-compose.yml logs -f identity-auth
```

## Partner-facing walkthrough

1. Sign in with a synthetic user and retrieve the development OTP from logs.
2. Complete KYC with synthetic document and selfie bytes. The simulated KYC
   vendor approves ordinary names; `Review`, `Reject` and `Retry` demonstrate
   the corresponding review paths.
3. Add a saved recipient. The recipient name is checked against the partner
   adapter and re-verified immediately before a transfer.
4. Request and lock an FX quote, then send a small transfer.
5. Show the transfer status, wallet hold, ledger entries, partner payout
   result, notification and append-only audit record.
6. Repeat the same request with the same idempotency key to demonstrate a
   stable result rather than a second money movement.
7. Open the staff API on `127.0.0.1:8095` or inspect it with `grpcurl` to show
   review, reconciliation and stuck-transfer controls. Local staff identities
   are synthetic and are not valid outside this compose stack.

Keep the first transfer below EUR 1,000 for the happy path. A larger transfer
demonstrates the compliance-review hold and the maker-checker path in the
back-office service.

## Failure scenarios to show partners

The simulated adapter supports controlled `DOWN`, `DECLINED` and `DELAYED`
scenarios. Set an override through the partner-adapters operations API in a
demo-only environment, or use the documented SQL fallback in
`backend/services/transfers/README.md`. The expected behavior is:

- payout failure compensates the wallet hold and ledger entries;
- a changed recipient name fails closed before money moves;
- missing device or session context is refused for a third-party payout;
- a duplicate idempotency key does not create a second transfer;
- a compliance hold remains visible until an authorized action clears it;
- a delayed or unavailable partner produces a visible, auditable terminal path.

Every scenario should end with evidence in the audit and reconciliation
services. Do not describe a simulated payout as real settlement.

## Integration boundary for a real partner

A partner replaces the implementation behind
`backend/services/partner-adapters` and its registry entry. The app, public
Connect APIs, transfers saga, ledger and compliance services do not change.
The live adapter must provide contract tests, timeout and retry behavior,
request signing, webhook verification, idempotent external references,
reconciliation data and explicit `LIVE_SANDBOX`/`LIVE_PROD` mode separation.

Before a partner demo is called production-ready, obtain a sandbox contract,
test credentials, webhook signing material, settlement files and operational
contacts. Until then, keep the simulator enabled only in this isolated demo
environment.

## Stop and reset

```sh
docker compose -f backend/docker-compose.yml --profile savings down -v
```

The `-v` flag removes only this stack's disposable Postgres volume and all
synthetic demo data.
