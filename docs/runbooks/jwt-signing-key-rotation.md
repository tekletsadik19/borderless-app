# Runbook: rotating identity-auth's token signing key

identity-auth signs every access token (EdDSA JWT, 10-minute lifetime,
`kid` header, see `backend/services/identity-auth/README.md`). This
runbook rotates that key **without logging anyone out**. Issue #78.

| | |
|---|---|
| Owner | platform on-call, with a second person approving (four eyes) |
| When | every 90 days; immediately if the key may be exposed |
| Duration | about 30 minutes of work, spread over one day of overlap |
| Drill | in staging first, every time the procedure or the code changes (#78's "done when") |

## Why nobody is logged out

- Refresh tokens are opaque random values stored as hashes in Postgres.
  They are not signed with this key, so rotating it never invalidates a
  session.
- Access tokens live 10 minutes. A token signed with the old key stays
  valid until it expires **as long as the old public key is still
  accepted** — hence the overlap below. Verifiers must accept every key
  listed in the JWKS and pick one by `kid`.
- `kid` is derived from the public key (first 8 bytes of its SHA-256,
  base64url — `token.NewSigner`), so the same key always has the same
  `kid`, whatever its source.

## Target state: the key lives in Cloud KMS

Terraform creates `projects/<prod>/locations/europe-west3/keyRings/prod-primary/cryptoKeys/jwt-signing`
(`backend/infra/terraform/envs/prod/kms.tf`):

- purpose `ASYMMETRIC_SIGN`, algorithm `EC_SIGN_ED25519` — the same
  EdDSA tokens as today, so clients and verifiers do not change. Cloud
  KMS offers Ed25519 at `SOFTWARE` protection level only (FIPS 140-2
  level 1). If an HSM-backed key (level 3) is required, set
  `jwt_signing_algorithm = "EC_SIGN_P256_SHA256"` and
  `jwt_signing_protection_level = "HSM"`; tokens then become ES256, a
  code change on both signer and verifiers.
- only `prod-identity-auth@` may sign (`roles/cloudkms.signerVerifier`)
  and read public keys (`roles/cloudkms.publicKeyViewer`). The private
  key cannot be exported by anyone, including us.
- asymmetric keys have no automatic rotation in Cloud KMS: rotation is
  this manual procedure, and a calendar reminder.

**Code still to write** (not in this change; identity-auth today loads
one PEM key from `JWT_PRIVATE_KEY_PEM`):

1. a `token.Signer` backed by KMS `AsymmetricSign`, configured with the
   full key *version* name to sign with
   (`JWT_KMS_SIGNING_KEY_VERSION=.../cryptoKeyVersions/<n>`);
2. verification against a key set: every `ENABLED` version of the key,
   fetched with `GetPublicKey` and cached (refresh every few minutes),
   selected by `kid`;
3. a JWKS endpoint publishing that set, for any service that verifies
   tokens itself instead of calling `IntrospectToken`.

### Procedure (target state)

Variables used below:

```sh
PROJECT=<prod project id>
KEY="--key=jwt-signing --keyring=prod-primary --location=europe-west3 --project=$PROJECT"
```

1. **Create the new version** (it is not used for anything yet):
   ```sh
   gcloud kms keys versions create $KEY
   gcloud kms keys versions list $KEY --filter='state=ENABLED'
   ```
   Note the new version number `N` and the current one `C`.
2. **Publish it before using it.** Wait until every identity-auth replica
   (and every verifier caching the JWKS) has refreshed its key set:
   check the JWKS endpoint lists both `kid`s. Wait at least one cache
   refresh interval.
3. **Switch signing to `N`**: change `JWT_KMS_SIGNING_KEY_VERSION` in
   `backend/infra/k8s/overlays/prod` through a reviewed pull request;
   Argo CD rolls identity-auth. New tokens carry the new `kid`; tokens
   signed with `C` still verify because `C` is still enabled.
4. **Overlap.** Keep `C` enabled for at least 24 hours — far longer than
   the 10-minute token lifetime plus clock skew and cache refresh, so a
   slow rollout or a rollback (step 3 reverted) is still safe.
5. **Disable `C`** (reversible for as long as it is not destroyed):
   ```sh
   gcloud kms keys versions disable C $KEY
   ```
   Watch identity-auth's `Unauthenticated` rate for an hour; if it rises,
   `gcloud kms keys versions enable C $KEY` and investigate.
6. **Destroy `C`** after 30 days disabled:
   `gcloud kms keys versions destroy C $KEY`. Destruction is scheduled
   30 days out (`destroy_scheduled_duration`) and can be cancelled with
   `gcloud kms keys versions restore` until then.
7. Record the rotation (date, versions, approver) in the change log.

**Compromise** (the key may have been used by someone else): do steps
1-3 immediately, skip the overlap, disable `C` as soon as identity-auth
signs with `N`. Once `C` is disabled, no token signed with it (genuine
or forged) verifies any more. Then review the audit trail for calls made
with tokens signed by `C` after the suspected exposure, and revoke the
sessions they used; there is no operator tool for bulk session
revocation yet (today only `ResetPin` revokes sessions), so that is a
gap to close before launch.

## Interim state: one PEM key from Secret Manager

Until the KMS signer exists, production reads
`prod-identity-auth-jwt-private-key-pem` (synced by the External
Secrets Operator into `identity-auth-secrets`, key `jwt-private-key-pem`).
Terraform creates the secret but **never its value**.

Generating a key (on a trusted workstation, never on a shared machine,
and never in CI):

```sh
openssl genpkey -algorithm ed25519 -out key.pem      # PKCS#8 PEM
gcloud secrets versions add prod-identity-auth-jwt-private-key-pem \
  --data-file=key.pem --project=$PROJECT
shred -u key.pem 2>/dev/null || rm -P key.pem
```

Rotation in this state cannot keep the old key verifying: identity-auth
holds exactly one key. Rotating (add a version as above, then restart
identity-auth once ESO has synced) makes every outstanding access token
fail verification; clients get `Unauthenticated`, call `RefreshToken`
with their (unaffected) refresh token and carry on. Nobody is logged out,
but every active client makes one extra round trip, so rotate at a quiet
hour. Removing that blip is exactly what the target state above is for.

## Drill in staging (each quarter, and before the first production rotation)

- [ ] sign in on a test device; note the access token's `kid`
- [ ] run the procedure in staging with an overlap of 15 minutes
- [ ] during the overlap, call an authenticated RPC with the *old* token: succeeds
- [ ] after the switch, a new token carries the new `kid`
- [ ] after disabling the old version, the test device keeps working
      without signing in again (it refreshes)
- [ ] write the outcome in the quarterly DR drill report
      (`docs/runbooks/disaster-recovery.md`, "Drill report template")
