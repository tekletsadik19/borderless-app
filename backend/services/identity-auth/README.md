# identity-auth

Onboarding, authentication, device binding and account freezing. Issues
the EdDSA access tokens every other service verifies. See
`docs/architecture/ARCHITECTURE.md` "Auth" and
[GitHub issue #14](https://github.com/tekletsadik19/borderless-app/issues/14).

## Status

Implemented and tested end to end: OTP sign-up/login, PIN, biometric
(device-bound) login, rotating refresh tokens, device management,
account freeze, and token introspection. **Not production-ready**: real
SMS/email delivery and real App Attest / Play Integrity verification
need vendor credentials, so those are simulated and the service refuses
to start unless `AUTH_ENV=development` (see "Configuration").

## Flow

1. `RequestOtp` → code delivered (dev: logged). 60s resend cooldown.
2. `VerifyOtp` → single-use `pre_auth_token` (10 min) + `is_new_user`.
3. New user: `SetPin` (pre-auth + PIN + device attestation) creates the
   account, binds the device and opens a session in one transaction.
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
7. `FreezeAccount` revokes every session and device at once; access
   tokens stop working on the next request (see below).

## Security design

| Concern | Decision |
| --- | --- |
| PIN storage | argon2id, PHC-encoded, per-PIN salt, OWASP parameters. 6 digits, no repeats or straight runs. 5 failures lock login for 15 min |
| OTP storage | HMAC-SHA256 keyed with `OTP_HMAC_SECRET`, bound to the request ID. 5 wrong guesses burn the code |
| Opaque tokens (pre-auth, refresh) | 256-bit random, only the SHA-256 is stored; spends are one conditional `UPDATE` |
| Access token | EdDSA JWT, 10 min, `alg` pinned, `iss`/`aud` validated, `kid` header |
| Revocation | Access tokens are stateless but the interceptor and `IntrospectToken` also check session and account state, so a freeze is immediate, not "after expiry" |
| Device binding | Ed25519 proof of possession over a server-issued single-use challenge; one public key can be bound once |
| Errors | Coarse on purpose: wrong/expired/unknown all return `Unauthenticated` |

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
```

## Configuration

| Variable | Required | Notes |
| --- | --- | --- |
| `DATABASE_URL` | yes | Postgres DSN |
| `OTP_HMAC_SECRET` | yes | at least 32 bytes |
| `JWT_PRIVATE_KEY_PEM` | outside dev | PKCS#8 Ed25519 private key |
| `APPLE_CLIENT_ID` | no | app bundle ID; enables Sign in with Apple |
| `AUTH_ENV` | dev only | `development` enables ephemeral key, logged OTPs, simulated attestation |
| `PORT` | no | default 8080 |

## Running the tests

```
go test ./internal/...            # unit tests, no database

docker run -d --name ida-pg -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=identity_auth -p 5437:5432 postgres:16-alpine
IDENTITY_AUTH_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5437/identity_auth?sslmode=disable" \
  go test -race ./...
```

## Known accepted vulnerability

Same as the other gRPC services: `govulncheck` flags `GO-2026-6443`
(grpc-go) with no stable fix yet. See `backend/services/transfers/README.md`.
