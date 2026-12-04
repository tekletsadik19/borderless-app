# backend/infra/terraform

GCP infrastructure as code, EU region only (GDPR data residency, see
`docs/architecture/ARCHITECTURE.md`).

**Status: written, never applied.** There is no GCP project wired up
yet. Both environments pass `terraform validate`, and production is
planned offline against mocked providers (`envs/prod/tests`), in CI
(`.github/workflows/infra-ci.yml`). Neither has been through a real
`plan`: run one, and read it, before the first apply.

```
modules/service-postgres/    one Cloud SQL instance + database + login per service
modules/write-once-bucket/   a GCS bucket with a retention policy
modules/project/             a project with its APIs (prod)
modules/org-policies/        organisation-policy constraints set on a project (prod)
modules/kms/                 a key ring and its keys, with rotation (prod)
modules/network/             VPC, private subnet, Private Service Access, Cloud NAT (prod)
modules/gke/                 private, hardened, regional GKE cluster (prod)
modules/service-identity/    a Workload Identity service account and its secrets (prod)
modules/cloud-armor/         edge WAF and rate limiting (prod)
modules/vpc-sc/              VPC Service Controls perimeter (prod)
envs/staging/                staging: a Postgres per service, KYC and audit buckets
envs/prod/                   production: everything, see "Production" below
```

The two shared modules gained optional inputs for production (CMEK,
backup location, DR replica, flags, ...). Every one defaults to the
previous behaviour: a mocked plan of staging is byte-for-byte the same
before and after.

## What it sets up, and why it is shaped this way

This holds the stateful half of an environment — the part that must
survive any deploy. The stateless half (the services) is deployed by
Argo CD from `backend/infra/k8s/overlays/staging` and is deliberately
unable to touch anything here.

- **A Postgres instance per service** (`service-postgres`). Private IP
  only, TLS required, point-in-time recovery on, deletion blocked both
  in Terraform and in the Cloud SQL API. Each service gets two logins on
  its own instance only:
  - an **owner**, created here, used only by the PreSync migration Job
    (`backend/infra/k8s/overlays/staging/migrations.yaml`);
  - a **runtime** login, which the Job creates itself with SELECT/INSERT
    plus UPDATE on a few tables (`backend/libs/pgaccess`). It is not
    created here on purpose: Cloud SQL gives every login created through
    its API superuser-like membership, which would defeat the point.
    Terraform only generates its password.

  The DSNs and password go to Secret Manager (`<env>-<service>-db-url`,
  `-db-owner-url`, `-db-runtime-password`), replicated in-region.
- **Write-once buckets** (`write-once-bucket`) for KYC documents and
  audit exports: objects cannot be overwritten or deleted until the
  retention period has passed. The policy is **not locked** by
  default — locking makes it permanent for everyone, forever, so it is
  a deliberate per-bucket switch (`lock_retention`) once compliance
  has fixed the retention period. The 5-year figure in
  `envs/staging/main.tf` is a placeholder, not a decision.

## Running it

```
cd backend/infra/terraform/envs/staging
terraform init -backend-config="bucket=<private state bucket>"
terraform plan -var project_id=<project> -var network=<vpc self link>
```

State contains the generated database passwords: the state bucket must
be private.

## Unverified against real Cloud SQL

The role handling is tested against a local Postgres (and in CI), not
Cloud SQL. Check on first apply that the owner login (a
`cloudsqlsuperuser` member) can create the schema in `public` and can
`CREATE ROLE`; if the platform restricts either, the migration Job fails
loudly at the first deploy rather than silently.

## Production (`envs/prod`)

Issues #77 (environment), #78 (secrets and keys), #80 (backups and DR).
**Nothing here has been applied.** The restore procedures are in
`docs/runbooks/disaster-recovery.md`, key rotation in
`docs/runbooks/jwt-signing-key-rotation.md`.

### What it creates

| File | What | Why |
|---|---|---|
| `main.tf` | the project (under a folder, on a billing account, no default VPC), its APIs; **the service list** | one place: staging and prod must agree, CI compares them |
| `main.tf` → `modules/org-policies` | no public IP on Cloud SQL or VMs, uniform bucket access, no public buckets, no service-account keys, EU-only resource locations, CMEK required for Cloud SQL, Storage, Secret Manager, Artifact Registry | the platform enforces it, not convention |
| `kms.tf` | key rings in europe-west3 (primary), europe-west1 (DR) and `europe` (EU multi-region buckets); 90-day rotation; the identity-auth **JWT signing key** (Ed25519, asymmetric) | CMEK on every data store; a key can only encrypt in its own location |
| `network.tf` | VPC with one private subnet, Private Service Access for Cloud SQL, Cloud NAT, flow logs; **private GKE**: private nodes and endpoint, authorised networks, Workload Identity, shielded nodes, Dataplane V2 (NetworkPolicy), Binary Authorization, CMEK for etcd Secrets and boot disks, REGULAR channel | nothing has a public IP |
| `databases.tf` | a Cloud SQL Postgres 16 per service: REGIONAL HA, private IP, TLS only, 7-day PITR, 30 daily backups in the EU multi-region, CMEK, CIS flags + pgAudit, deletion protection; a **DR replica in europe-west1** for the ledger | RPO ≤ 5 min for the ledger |
| `identities.tf` | per service a Workload Identity account (its runtime DSN, its own app secrets, `cloudsql.client` on its own instance only) and per database a separate `-migrate` account (owner DSN) | a compromised pod cannot read another service's secrets, or its own schema owner's |
| `storage.tf` | write-once KYC, statements and audit buckets (EU multi-region, CMEK); Artifact Registry with immutable tags | |
| `dr.tf` | a daily logical export of every database to a write-once bucket in europe-west1 under the DR key (Workflows + Cloud Scheduler) | a copy independent of Cloud SQL backups and of the primary key ring |
| `security.tf` | Cloud Armor (OWASP CRS 3.3 rules + per-IP rate limit, adaptive protection) with a global IP and managed certificate for the future api-gateway; the Binary Authorization policy; the VPC Service Controls perimeter | |
| `monitoring.tf` | alerts: ledger invariant violated; daily export failed | the DR runbook relies on both |

Secret **values** are never in Terraform code. Database passwords are
generated (and so are in state, as in staging); application secrets
(partner credentials, OTP key, interim JWT key, Temporal client
certificate) are created empty and filled by a person with
`gcloud secrets versions add` (`terraform output app_secrets` lists them).

### Inputs a human must provide

In a `prod.tfvars` (git-ignored; `envs/prod/terraform.tfvars.example`
shows the shape):

| Input | What |
|---|---|
| `project_id` | the production project id to create (globally unique) |
| `folder_id` | the folder it goes in (needs an organisation) |
| `billing_account` | billing account id |
| `master_authorized_networks` | RFC 1918 ranges that may reach the GKE control plane (bastion or VPN) |
| `api_domain` | the API hostname; its DNS must point at `terraform output api_ip` for the certificate to issue |
| `vpc_sc_access_policy_id` | the organisation's Access Context Manager policy; without it no perimeter is created |
| `vpc_sc_access_members` / `_cidrs` | who may call the protected APIs from outside (Terraform's own identity, operators) |
| `alert_notification_channels` | on-call channels |
| a state bucket | private, versioned, CMEK, EU, in a separate admin project: `-backend-config="bucket=..."` |

And decisions to confirm: retention periods (placeholders, buckets stay
unlocked until compliance fixes them), `db_tier`, `dr_replica_services`,
the partner list.

### Permissions to apply it

The identity running Terraform needs, beyond project-level roles:
`roles/resourcemanager.projectCreator` on the folder,
`roles/billing.user` on the billing account,
`roles/orgpolicy.policyAdmin` (organisation level only) for
`modules/org-policies`, and `roles/accesscontextmanager.policyAdmin`
for the perimeter. Better still, move the organisation policies to the
folder, where a project owner cannot loosen them.

### Planning it

```
cd backend/infra/terraform/envs/prod
terraform init -backend-config="bucket=<prod state bucket>"
terraform plan -var-file=prod.tfvars -out=prod.plan
```

Offline, with no credentials (what CI runs):

```
terraform init -backend=false && terraform validate && terraform test
```

### Rollout order (switches that start in observe-only mode)

1. Apply with the defaults: Cloud Armor in preview, Binary Authorization
   in dry run, VPC Service Controls in dry run.
2. Fill the application secrets; then apply `backend/infra/argocd/prod.yaml`
   once the first promotion (#84) has pinned images
   (`backend/infra/k8s/check-prod.sh` passes).
3. After a week of clean logs: `cloud_armor_preview = false`,
   `binauthz_enforce = true` (mirror third-party images into the
   registry or list them in `binauthz_allowed_image_patterns` first),
   `vpc_sc_enforce = true`. Then run the exfiltration test from #77:
   from outside the perimeter, with valid credentials, copy an object out
   of a prod bucket and read a secret — both must be refused.

### Not verified, check on first apply

- Cloud SQL accepting the EU multi-region as backup location for a CMEK
  instance (`db_backup_location = "eu"`). If it refuses, use the primary
  region: the DR replica and the daily exports still cover region loss.
- `pgaudit.log` and the other flags being accepted as written.
- The export workflow's connector call and the Cloud SQL instances'
  service accounts writing to a CMEK bucket in another region.
- Ed25519 in Cloud KMS is SOFTWARE-protection only (documented
  by Google); see the rotation runbook for the HSM alternative.

## Not here yet

- BigQuery, Linkerd, managed Kafka and Redis.
- Staging counterparts of the production additions (private cluster,
  identities, ESO): staging still takes the VPC as an input.
- A standby GKE cluster in the DR region (region loss means creating
  one; see the DR runbook).
- Restricting which Google APIs the VPC may reach
  (`vpc_accessible_services`, needs restricted.googleapis.com DNS).
- Promotion of staging digests to prod (#84).
