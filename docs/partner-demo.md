# Partner demo: production-shaped sandbox

This runbook demonstrates the Borderless app and backend together without real
partner credentials or real customer data. It uses the same service contracts,
authentication, ledger, compliance checks, audit trail, idempotency keys and
partner-adapter boundary used by a production deployment. Only the external
partner calls are simulated.

## Start the sandbox

From the repository root, use the loopback-only command when running the
backend on a simulator:

```sh
docker compose -f backend/docker-compose.yml --profile savings up --build -d
docker compose -f backend/docker-compose.yml --profile savings ps
curl -fsS http://127.0.0.1:8081/healthz
```

For a physical iPhone on the same Wi-Fi network, use the LAN override. Find
the Mac's current Wi-Fi address with `ipconfig getifaddr en0` and substitute
it below:

```sh
export BORDERLESS_LAN_IP=192.168.0.101
docker compose -f backend/docker-compose.yml \
  -f backend/docker-compose.lan.yml --profile savings up --build -d
curl -fsS "http://${BORDERLESS_LAN_IP}:8081/healthz"
```

The LAN override exposes only the mobile-facing HTTP ports. Postgres, internal
gRPC ports and the staff gRPC API remain loopback-only. Do not use the LAN
override on an untrusted network, and do not use it as a production exposure.

The stack is bound to loopback only. Its local-only secrets and
`ALLOW_DEV_PII_KEY` setting must never be copied into staging or production.
The production manifests explicitly disable simulated partners.

The iOS app can be launched against the sandbox with these debug arguments:

```text
-AUTH_BASE_URL http://192.168.0.101:8081
-SAVINGS_BASE_URL http://192.168.0.101:8082
-WALLET_BASE_URL http://192.168.0.101:8083
-QUOTES_BASE_URL http://192.168.0.101:8084
-TRANSFERS_BASE_URL http://192.168.0.101:8085
-RECIPIENTS_BASE_URL http://192.168.0.101:8086
-KYC_BASE_URL http://192.168.0.101:8089
```

Replace `192.168.0.101` with the Mac's current LAN address. These HTTP
URLs are for a Debug build only; release builds must use HTTPS and a real
gateway hostname.

## Free internet demo with Cloudflare Tunnel

The repository includes a local tunnel route that mirrors the production
gateway paths. It exposes only the mobile-facing Connect services through one
HTTPS hostname; Postgres, Temporal, internal gRPC, ledger, audit and staff
APIs remain private.

Install `cloudflared`, create a named tunnel and DNS route in Cloudflare, then
copy and edit the example configuration:

```sh
cp backend/cloudflared/config.yml.example backend/cloudflared/config.yml
# Replace REPLACE_WITH_TUNNEL_ID, REPLACE_WITH_CREDENTIALS_FILE and
# api.example.com in backend/cloudflared/config.yml.
cloudflared tunnel --config backend/cloudflared/config.yml run
```

Start the compose stack first with the normal loopback-only command. Set every
configured iOS backend URL to the same HTTPS hostname, for example:

```text
-API_BASE_URL https://api.example.com
-AUTH_BASE_URL https://api.example.com
-SAVINGS_BASE_URL https://api.example.com
-WALLET_BASE_URL https://api.example.com
-QUOTES_BASE_URL https://api.example.com
-TRANSFERS_BASE_URL https://api.example.com
-RECIPIENTS_BASE_URL https://api.example.com
-KYC_BASE_URL https://api.example.com
```

This is suitable for a synthetic partner demonstration, not production. Keep
the Mac online, use synthetic data only, and protect the hostname with
Cloudflare Access or an equivalent partner allowlist. Never commit
`backend/cloudflared/config.yml` or tunnel credential files.

### No-domain Quick Tunnel

If the Cloudflare account has no domain, use the temporary free URL instead of
the named-tunnel configuration above. The local Caddy edge combines all
mobile-facing services behind one port while keeping internal services private:

```sh
docker compose -f backend/docker-compose.yml \
  -f backend/docker-compose.tunnel.yml --profile savings up --build -d
cloudflared tunnel --url http://127.0.0.1:8180
```

Use the `https://*.trycloudflare.com` URL printed by `cloudflared` for every
configured iOS backend URL (`AUTH_BASE_URL`, `SAVINGS_BASE_URL`, `WALLET_BASE_URL`,
`QUOTES_BASE_URL`, `TRANSFERS_BASE_URL`, `RECIPIENTS_BASE_URL` and `KYC_BASE_URL`).
The URL is temporary and changes when the tunnel restarts, so this is for a
live partner demo only, not a production or permanent staging environment.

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
