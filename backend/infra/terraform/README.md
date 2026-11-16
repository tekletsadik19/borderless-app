# backend/infra/terraform

GCP infrastructure as code, EU region only (GDPR data residency, see
`docs/architecture/ARCHITECTURE.md`).

**Status: written, never applied.** There is no GCP project wired up
yet and this code has not been through `terraform validate` or `plan`
(Terraform was not available where it was written). Run both, and read
the plan, before the first apply.

```
modules/service-postgres/    one Cloud SQL instance + database + login per service
modules/write-once-bucket/   a GCS bucket with a retention policy
envs/staging/                staging: a Postgres per service, KYC and audit buckets
```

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

## Not here yet

- GKE cluster, VPC and private services access (this code takes the
  VPC as an input), IAM, BigQuery, Linkerd.
- Syncing the Secret Manager secrets into the Kubernetes Secrets the
  staging overlay references (External Secrets or the Secret Manager
  CSI driver).
- Managed Kafka, Redis and Temporal.
- Production (`envs/production`): same modules with
  `high_availability = true`.
