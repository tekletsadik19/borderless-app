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
  in Terraform and in the Cloud SQL API. Each service gets one login
  for its own instance only. The resulting DSN is written to Secret
  Manager as `<env>-<service>-db-url`, replicated in-region.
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

## Not here yet

- GKE cluster, VPC and private services access (this code takes the
  VPC as an input), IAM, BigQuery, Linkerd.
- Syncing the Secret Manager secrets into the Kubernetes Secrets the
  staging overlay references (External Secrets or the Secret Manager
  CSI driver).
- **Insert/select-only database roles.** Each service's login owns its
  schema, because services run their own migrations at startup. Giving
  the running service a narrower role than the one that migrates needs
  migrations to move into a separate job first. Until then the
  append-only rule is enforced by the triggers in each service's
  migrations, which bind the owner and superusers too.
- Managed Kafka, Redis and Temporal.
- Production (`envs/production`): same modules with
  `high_availability = true`.
