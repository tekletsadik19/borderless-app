# One workload's Google identity: a service account that only the
# workload's Kubernetes service account can act as (Workload Identity),
# allowed to read only its own secrets and to connect only to its own
# Cloud SQL instance. No key is ever created for it (and the
# iam.disableServiceAccountKeyCreation policy makes sure nobody can).
#
# It also creates the workload's application secrets (partner
# credentials, signing material) as empty containers: their values are
# added out of band (`gcloud secrets versions add`), so no secret value
# ever passes through Terraform code or state.

variable "project_id" {
  type = string
}

variable "environment" {
  type = string
}

variable "name" {
  description = "Workload name, e.g. \"ledger\" or \"ledger-migrate\". Also the Kubernetes service account's name."
  type        = string

  validation {
    condition     = length(var.name) <= 25
    error_message = "Service account ids are at most 30 characters including the \"prod-\" style environment prefix."
  }
}

variable "namespace" {
  type    = string
  default = "borderless"
}

variable "workload_pool" {
  description = "<project>.svc.id.goog of the cluster."
  type        = string
}

variable "readable_secrets" {
  description = "Existing secrets this workload may read, label -> full secret id (projects/<p>/secrets/<id>). Labels are static so the plan knows the set."
  type        = map(string)
  default     = {}
}

variable "app_secrets" {
  description = "Application secrets to create for this workload (values added out of band) and let it read: short name -> description. Secret id becomes <environment>-<name>-<short name>."
  type        = map(string)
  default     = {}
}

variable "secret_replicas" {
  description = "Secret Manager replica locations for app_secrets, location -> CMEK key in that location."
  type        = map(string)
}

variable "cloudsql_instance" {
  description = "Name of the one Cloud SQL instance this workload may connect to with cloudsql.client, or null."
  type        = string
  default     = null
}

variable "labels" {
  type    = map(string)
  default = {}
}

resource "google_service_account" "this" {
  project      = var.project_id
  account_id   = "${var.environment}-${var.name}"
  display_name = "${var.environment} ${var.name} (Workload Identity: ${var.namespace}/${var.name})"
}

# Only pods running as KSA <namespace>/<name> can act as this account.
resource "google_service_account_iam_member" "workload_identity" {
  service_account_id = google_service_account.this.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "serviceAccount:${var.workload_pool}[${var.namespace}/${var.name}]"
}

resource "google_secret_manager_secret" "app" {
  for_each = var.app_secrets

  project   = var.project_id
  secret_id = "${var.environment}-${var.name}-${each.key}"
  labels    = merge(var.labels, { workload = var.name })

  annotations = {
    description = each.value
  }

  replication {
    user_managed {
      dynamic "replicas" {
        for_each = var.secret_replicas
        content {
          location = replicas.key

          dynamic "customer_managed_encryption" {
            for_each = replicas.value == null ? [] : [replicas.value]
            content {
              kms_key_name = customer_managed_encryption.value
            }
          }
        }
      }
    }
  }
}

locals {
  readable = merge(
    var.readable_secrets,
    { for k, s in google_secret_manager_secret.app : "app-${k}" => s.id },
  )
}

# secretAccessor on each secret individually, never on the project.
resource "google_secret_manager_secret_iam_member" "accessor" {
  for_each = local.readable

  project   = var.project_id
  secret_id = each.value
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.this.email}"
}

# cloudsql.client is a project-level role; the condition narrows it to
# this workload's own instance.
resource "google_project_iam_member" "cloudsql_client" {
  count = var.cloudsql_instance == null ? 0 : 1

  project = var.project_id
  role    = "roles/cloudsql.client"
  member  = "serviceAccount:${google_service_account.this.email}"

  condition {
    title      = "only-${var.cloudsql_instance}"
    expression = "resource.name == \"projects/${var.project_id}/instances/${var.cloudsql_instance}\" && resource.service == \"sqladmin.googleapis.com\""
  }
}

output "email" {
  value = google_service_account.this.email
}

output "member" {
  value = "serviceAccount:${google_service_account.this.email}"
}

output "app_secret_ids" {
  description = "short name -> secret_id of the application secrets created here."
  value       = { for k, s in google_secret_manager_secret.app : k => s.secret_id }
}
