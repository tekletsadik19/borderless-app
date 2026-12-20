# identity-auth

Onboarding, authentication, device binding and account freezing. Issues
the EdDSA access tokens every other service verifies. See
`docs/architecture/ARCHITECTURE.md` "Auth" and
[GitHub issue #14](https://github.com/tekletsadik19/borderless-app/issues/14).

## Status

Implemented and tested end to end: OTP sign-up/login, PIN, biometric
(device-bound) login, rotating refresh tokens, device management,
signed-in PIN change, account freeze, and token introspection, served to
mobile apps over the Connect protocol. **Not production-ready**: real
SMS/email delivery and real App Attest / Play Integrity verification
need vendor credentials, so those are simulated and the service refuses
to start unless `AUTH_ENV=development` (see "Configuration").

## Flow

1. `RequestOtp` → code delivered (dev: logged). 60s resend cooldown.
2. `VerifyOtp` → single-use `pre_auth_token` (10 min) + `is_new_user`.
3. New user: `SetPin` (pre-auth + PIN + device attestation) creates the
   account, binds the device and opens a session in one transaction.
   A device key belongs to one account: signing up a second account from the
   same device fails with `FAILED_PRECONDITION` (checked before the one-time
   sign-in is spent, so the person can retry on another device). The key is
   never moved between accounts.
   Returning user: `Login` with PIN + pre-auth, or biometric:
   `CreateLoginChallenge` then `Login` with the device's signature.
4. `RefreshToken` rotates the refresh token. Presenting an already-used
   refresh token is treated as theft: the whole session is revoked.
5. `VerifyAppleIdentity` is an alternative to steps 1-2: Sign in with Apple
   yields the same kind of pre-auth token (account id `apple:<subject>`,
   separate from any phone account), so `SetPin` / `Login` are unchanged.
   The token's nonce claim must be the SHA-256 (hex) of the raw nonce the
   app sends, RS256 is pinned, and audience must equal `APPLE_CLIENT_ID`
   (the bundle ID). Without `APPLE_CLIENT_ID` the RPC answers Unimplemented.
6. `ResetPin` (forgot passcode): after OTP or Apple verification of an
   existing account, sets a new PIN, clears any lockout, revokes **every**
   existing session (devices stay bound) and opens a fresh session.
7. `ChangePin` (signed in): verifies the current PIN against the same
   failure counter and 15-minute lockout as login, then sets the new one
   and ends every *other* session. Refusals (wrong current with attempts
   left, locked with retry time, weak new, same as current) are returned in
   the response rather than as errors, so the app can explain them. A
   refusal about the *new* PIN never counts as a failed attempt.
8. `FreezeAccount` revokes every session and device at once; access
   tokens stop working on the next request (see below).

## Security design

| Concern | Decision |
| --- | --- |
| PIN storage | argon2id, PHC-encoded, per-PIN salt, OWASP parameters. 6 digits, no repeats or straight runs. 5 failures lock login for 15 min |
| OTP storage | HMAC-SHA256 keyed with `OTP_HMAC_SECRET`, bound to the request ID. 5 wrong guesses burn the code |
| Opaque tokens (pre-auth, refresh) | 256-bit random, only the SHA-256 is stored; spends are one conditional `UPDATE` |
| Access token | EdDSA JWT, 10 min, `alg` pinned, `iss`/`aud` validated, `kid` header |
| Revocation | Access tokens are stateless but the interceptor and `IntrospectToken` also check session and account state, so a freeze is immediate, not "after expiry" |
| Device binding | iOS uses Ed25519; Android uses hardware-backed P-256 from Keystore/StrongBox. Both prove possession over a server-issued single-use challenge; one public key can be bound once |
| Errors | Coarse on purpose: wrong/expired/unknown all return `Unauthenticated` |

## Transports

| Port | Protocol | Exposes | For |
| --- | --- | --- | --- |
| `PORT` (8080) | gRPC | `IdentityService`, `TokenIntrospectionService` | other services |
| `HTTP_PORT` (8081) | Connect (unary, `application/proto`) over HTTP | `IdentityService` only; `/healthz` | iOS and Android |

`libs/connectbridge` serves the generated gRPC service descriptors over
the Connect protocol, running the same handlers and the same auth
interceptor, so behaviour and error mapping exist once. Introspection is
deliberately not on the public port. TLS terminates at the ingress.

## Layout

```
internal/pin/        PIN policy + argon2id hash/verify
internal/otp/        code generation, keyed hashing, Sender port (LogSender for dev)
internal/attest/     Verifier port; SimulatedVerifier (proof of possession only)
internal/token/      EdDSA JWT issue/verify
internal/apple/      Sign in with Apple token verification + cached JWKS
internal/auth/       domain service + Store port (unit-tested with an in-memory store)
internal/postgres/   pool, embedded migrations, Store implementation
internal/server/     gRPC handlers, auth interceptor, error mapping
(libs) connectbridge/  Connect-protocol HTTP front for the gRPC service
e2e/                 end-to-end tests against the running docker-compose stack
```

## Configuration

| Variable | Required | Notes |
| --- | --- | --- |
| `DATABASE_URL` | yes | Postgres DSN |
| `OTP_HMAC_SECRET` | yes | at least 32 bytes |
| `PII_KMS_KEY_NAME` | production | Cloud KMS crypto-key resource used to wrap PII DEKs; production does not mount a raw KEK |
| `PII_REQUIRE_KMS` | production | set to `true` to fail closed if the KMS key is missing |
| `PII_KEK` | staging/local compatibility | base64 32-byte local key-encryption key for piivault |
| `PII_BLIND_INDEX_KEY` | yes outside dev | base64 32-byte blind-index key |
| `PII_KEK_NAME` | staging/local | key version/name recorded with locally wrapped DEKs |
| `PII_SHRED_TOKEN` | yes outside dev | token accepted only by the internal retention shred endpoint |
| `JWT_PRIVATE_KEY_PEM` | outside dev | PKCS#8 Ed25519 private key |
| `APPLE_CLIENT_ID` | no | app bundle ID; enables Sign in with Apple |
| `AUTH_ENV` | dev only | `development` enables ephemeral key, logged OTPs, simulated attestation |
| `ALLOW_DEV_PII_KEY` | dev only | explicitly permits the local piivault key; never set in staging/prod |
| `PII_BACKFILL` | migration only | when `true`, seals legacy plaintext identifier rows, verifies zero remain, and exits |
| `PII_VERIFY` | migration only | when `true`, verifies zero legacy plaintext identifier rows and exits; normal startup also fails closed if any remain |
| `PORT` | no | gRPC port, default 8080 |
| `HTTP_PORT` | no | Connect HTTP port, default 8081 |
| `OTP_RESEND_COOLDOWN_SECONDS` | dev only | shortens the 60s resend cooldown so automated flows can run |

## Running it locally

```
docker compose -f backend/docker-compose.yml up --build -d   # Postgres + identity-auth
curl http://127.0.0.1:8081/healthz
docker compose -f backend/docker-compose.yml logs identity-auth   # OTPs appear here in dev
```

The iOS app uses it when launched with `-AUTH_BASE_URL http://127.0.0.1:8081`
(Debug builds only). Release builds read `BorderlessAuthURL` from Info.plist
and accept https only; with neither, the app falls back to its in-memory stub.

## Running the tests

```
go test ./internal/...            # unit tests, no database

docker run -d --name ida-pg -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=identity_auth -p 5437:5432 postgres:16-alpine
IDENTITY_AUTH_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5437/identity_auth?sslmode=disable" \
  go test -race ./...

# end to end, through the docker-compose stack (real HTTP, real Postgres):
go test -tags e2e -count=1 ./e2e/
```

iOS: `LIVE_IDENTITY_URL=http://127.0.0.1:8081 swift test --filter LiveIdentityTests`
in `ios/Packages/BorderlessNetworking` (real Swift client against this service),
and `ios/tools/live-auth-ui-test.sh` (the real app, driven through sign-up).

## Before production

Not done, and each needs something outside this repo: a real SMS/email
`otp.Sender`; App Attest / Play Integrity verification (the iOS client's
`SimulatedAttestation` is the one function to replace); a stable
`JWT_PRIVATE_KEY_PEM` from a secret manager and key rotation; per-IP rate
limiting at the ingress; and moving `connectbridge` to `backend/libs` when a
second service needs the same front.

## Known accepted vulnerability

Same as the other gRPC services: `govulncheck` flags `GO-2026-6443`
(grpc-go) with no stable fix yet. See `backend/services/transfers/README.md`.
