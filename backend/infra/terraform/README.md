# backend/infra/terraform

**Status: not yet implemented.**

Will hold GCP infra as code: GKE cluster, VPC, IAM, Cloud SQL
(PostgreSQL) or self-managed Postgres on GKE per service, Secret
Manager, BigQuery dataset for analytics, and the Terraform Cloud/CI
wiring that applies changes on merge to `main`.

EU region only, per the regulatory strategy in
`docs/architecture/ARCHITECTURE.md` (GDPR data residency).
