# back-office

The staff API: the **only** way Borderless staff act on customers. It holds
no customer data; it calls the services that own the data and keeps only
the staff side of each action — maker-checker requests and decisions, and
case notes — append-only in its own Postgres. The console UI is #65.

Internal only: never routed by the public api-gateway, never generated for
the apps (`exclude_types` in `proto/buf.gen.yaml`).

## Who is calling: staff authentication

Production: staff reach the service only through **Google Cloud
Identity-Aware Proxy**. IAP adds a signed JWT to every request in
`x-goog-iap-jwt-assertion`; `internal/staffauth` verifies it on every call,
on both ports:

- ES256 only (the algorithm is pinned, never taken from the token header),
  signed by a current key from `https://www.gstatic.com/iap/verify/public_key-jwk`
  (cached for an hour, refreshed on an unknown key ID at most once a minute,
  stale keys kept while Google is unreachable, no key ⇒ refuse);
- `iss` = `https://cloud.google.com/iap`, `aud` = `IAP_AUDIENCE`
  (`/projects/PROJECT_NUMBER/global/backendServices/SERVICE_ID`), `exp` and
  `iat` required (30s leeway), a `sub`, and a plain `email`;
- optionally `hd` = `IAP_HOSTED_DOMAIN` (the Google Workspace domain).

A request that did not come through IAP — another pod, a port-forward — has
no valid assertion and is refused. Anything missing or contradictory in the
configuration stops the service from starting.

Local development only: `STAFF_DEV_IDENTITY=dev@borderless.local` replaces
IAP; the `x-dev-staff-email` header picks another identity so two people can
be simulated for maker-checker. The service refuses to start with both
`IAP_AUDIENCE` and `STAFF_DEV_IDENTITY`, and `check-prod.sh` refuses
`STAFF_DEV_IDENTITY` in the prod overlay.

## What they may do: roles

Roles: `support`, `compliance`, `finance`, `admin`. The staff directory is a
JSON file, `STAFF_ROLES_FILE` (a ConfigMap in clusters; `STAFF_ROLES` inline
JSON for local development):

```json
{"staff": {"amina@borderless.example": ["support"],
           "dawit@borderless.example": ["finance", "compliance"]}}
```

Why a reviewed file rather than Google Groups: IAP's assertion carries no
group membership, so groups would need a Cloud Identity API lookup and its
own caching and failure mode. A file in git makes every grant a reviewed,
dated pull request — the access-review evidence auditors ask for — and a
typo (unknown role, malformed address, duplicate) stops the service rather
than granting or dropping access. Gate *reaching* the app with a Google
Group on IAP's access policy; grant *roles* here.

Every RPC names the roles it admits (`internal/rbac/policy.go`); an RPC with
no rule, or a person with no role, is denied (`WhoAmI` alone admits any
authenticated staff member). The table test in `rbac_test.go` spells the
whole matrix out.

| RPC | support | compliance | finance | admin |
| --- | :-: | :-: | :-: | :-: |
| GetCustomer, ListCustomerTransfers, GetTransfer, notes | ✓ | ✓ | ✓ | ✓ |
| ListOpenHolds |  | ✓ |  | ✓ |
| ListReconciliationExceptions, RunSafeguardingCheck |  |  | ✓ | ✓ |
| FreezeAccount (one person) | ✓ | ✓ |  | ✓ |
| Create / Get / List / Withdraw approvals | ✓ | ✓ | ✓ | ✓ |
| Approve / Reject / RetryApprovalExecution |  | ✓ | ✓ | ✓ |

## Maker-checker (four eyes)

| Action | maker | checker |
| --- | --- | --- |
| refund a transfer | support, finance, admin | finance, admin |
| release a compliance hold | compliance, admin | compliance, admin |
| unfreeze an account | support, compliance, admin | compliance, admin |
| change a sender's limit tier (limit override) | compliance, admin | compliance, admin |
| manual ledger adjustment (recorded only) | finance, admin | finance, admin |

A maker creates a request with a reason; a **different** person with a
checker role approves or rejects it before it expires (`APPROVAL_TTL`,
default 24h). The maker can withdraw it. The maker can never decide their
own request — enforced by `internal/approval` and again by a trigger in the
database.

Storage: `approval_requests`, `approval_decisions` (primary key = request:
the first decision wins) and `approval_executions` (any number of failed
attempts, at most one success: a unique partial index). All write-once
(triggers reject UPDATE, DELETE and TRUNCATE for every role); a request's
status is derived, never overwritten, so `MutableTables` is empty.

Execution, exactly once: approval stores the decision, then carries the
action out under a Postgres advisory lock on the request, re-reading its
state under the lock, and records the attempt. Each downstream call is
idempotent too — a refunded transfer, an already released hold and an
active account all answer "done" — and carries the approval ID
(`x-request-id`, and `request_id` / `cleared_by` / the refund reason). A
failed or interrupted execution shows as `FAILED` / `NOT_STARTED` and a
checker (never the maker) runs `RetryApprovalExecution`.

The ledger adjustment kind is a recorded decision only: the ledger has no
reviewed adjustment API yet, so finance posts it outside this service.

## Audit

Every action writes to the audit service (actor = staff e-mail, action
`backoffice.<object>.<verb>`, target, reason; details carry references, and a
note's text never leaves this service):

- **Writes fail closed.** Notes, requests and decisions are audited inside
  their transaction (no record, no commit; a record whose write then failed
  is followed by a FAILED record). Freeze and every execution audit their
  intent (`…freeze.requested`, `…approved`, `…execution_retried`) before
  calling the owning service, then the outcome (`…executed`). Audit down ⇒
  UNAVAILABLE and nothing happened.
- **Reads are audited after the read** (`backoffice.customer.viewed`, …). If
  that write fails the data is still returned — support must not be blinded
  by an audit outage while a customer is on the phone — and the full record
  is logged at ERROR (`AUDIT WRITE FAILED`) for alerting and replay.
- Permission denials are audited best-effort (`backoffice.access.denied`).

## Downstream

| Need | Call |
| --- | --- |
| account, freeze, unfreeze | identity-auth `identityadmin.v1.AccountAdminService` (internal port only) |
| balances | wallet `GetBalances` as the customer (`x-user-id`) |
| saved recipients | recipients `ListRecipients` as the customer |
| transfers, refund | transfers `ListTransfers` / `GetTransfer` / `RequestRefund` as the customer |
| holds | compliance `ListOpenHolds`, `GetHoldStatus`, `ClearHold` |
| limit tier | compliance `GetAccountTier`, `SetAccountTier` (idempotent on the approval ID) |
| reconciliation | reconciliation `ListExceptions`, `RunSafeguardingCheck` |

## Configuration

| Variable | |
| --- | --- |
| `DATABASE_URL` | this service's Postgres |
| `IAP_AUDIENCE`, `IAP_HOSTED_DOMAIN`, `IAP_JWKS_URL` | production staff authentication |
| `STAFF_DEV_IDENTITY` | local development only |
| `STAFF_ROLES_FILE` / `STAFF_ROLES` | the staff directory |
| `APPROVAL_TTL` | default `24h` |
| `AUDIT_ADDR`, `IDENTITY_ADDR`, `TRANSFERS_ADDR`, `WALLET_ADDR`, `RECIPIENTS_ADDR`, `COMPLIANCE_ADDR`, `RECONCILIATION_ADDR` | owning services |
| `PORT` (8080 gRPC), `HTTP_PORT` (8081 Connect, for the console) | |

## Not yet

- The IAP-fronted load balancer itself (backend service, OAuth client,
  certificate, an ingress allow rule) — with the console (#65).
- A full transfer *event* timeline: transfers exposes the saga's current
  state only.
- Encrypting note bodies with `libs/piivault`.
- Mesh-level caller identity on the owning services' internal ports.
