# Staging's stateful infrastructure: everything Argo CD must never be
# able to prune. The stateless services are deployed separately from
# backend/infra/k8s/overlays/staging.

variable "project_id" {
  type = string
}

variable "region" {
  description = "EU only (GDPR data residency, docs/architecture/ARCHITECTURE.md)."
  type        = string
  default     = "europe-west1"

  validation {
    condition     = startswith(var.region, "europe-")
    error_message = "Borderless data stays in the EU: region must be a europe-* region."
  }
}

variable "network" {
  description = "Self link of the VPC the GKE cluster runs in, with private services access configured."
  type        = string
}

locals {
  environment = "staging"

  # Every service that has a DATABASE_URL in backend/infra/k8s/base.
  services_with_postgres = [
    "ledger",
    "quotes-fx",
    "compliance",
    "partner-adapters",
    "identity-auth",
    "savings",
    "wallet",
    "recipients",
    "reconciliation",
    "audit",
    "chat",
    "growth",
    "billpay",
    "scheduler",
    "notifications",
    "back-office",
  ]
}

module "postgres" {
  source   = "../../modules/service-postgres"
  for_each = toset(local.services_with_postgres)

  service     = each.key
  environment = local.environment
  region      = var.region
  network     = var.network
}

# Retention periods below are placeholders pending a compliance
# decision; both buckets stay unlocked (lock_retention = false) until
# that is made, because locking is irreversible.
module "kyc_documents" {
  source = "../../modules/write-once-bucket"

  name           = "${var.project_id}-${local.environment}-kyc-documents"
  location       = var.region
  retention_days = 5 * 365
}

module "audit_exports" {
  source = "../../modules/write-once-bucket"

  name           = "${var.project_id}-${local.environment}-audit-exports"
  location       = var.region
  retention_days = 5 * 365
}

output "database_secrets" {
  description = "Per service, the Secret Manager secrets to sync into the Kubernetes Secrets the staging overlay names (see modules/service-postgres)."
  value       = { for service, pg in module.postgres : service => pg.secrets }
}
