# A VPC Service Controls perimeter around the production project.
#
# Inside the perimeter, the restricted Google APIs (Cloud SQL, Storage,
# Secret Manager, KMS, ...) answer only to callers inside it or matching
# the access level. A stolen credential used from outside — or a
# compromised workload copying data to a bucket in another project — is
# refused by the API itself. That is the exfiltration test in #77.
#
# Rolled out in two steps, as Google recommends:
#   enforce = false  the configuration is a dry run: violations are only
#                    logged (look for "dryRun": true in the audit logs)
#   enforce = true   the same configuration is enforced
#
# Not restricted yet: which Google APIs the VPC itself may reach
# (vpc_accessible_services). Doing that needs private DNS sending
# *.googleapis.com to restricted.googleapis.com; a follow-up once the
# perimeter has run in dry-run mode.
#
# Cannot be validated without an organisation: the access policy is an
# organisation-level resource, and creating a perimeter needs
# roles/accesscontextmanager.policyAdmin on it.

variable "access_policy_id" {
  description = "Numeric id of the organisation's Access Context Manager policy (gcloud access-context-manager policies list --organization=<org>)."
  type        = string
}

variable "name" {
  description = "Perimeter name: letters, digits and underscores only."
  type        = string
}

variable "project_number" {
  description = "Number (not id) of the project to protect."
  type        = string
}

variable "enforce" {
  type    = bool
  default = false
}

variable "restricted_services" {
  type = list(string)
  default = [
    "sqladmin.googleapis.com",
    "storage.googleapis.com",
    "secretmanager.googleapis.com",
    "cloudkms.googleapis.com",
    "container.googleapis.com",
    "artifactregistry.googleapis.com",
    "bigquery.googleapis.com",
    "logging.googleapis.com",
    "monitoring.googleapis.com",
    "iamcredentials.googleapis.com",
    "sts.googleapis.com",
    "binaryauthorization.googleapis.com",
    "containeranalysis.googleapis.com",
    "cloudscheduler.googleapis.com",
  ]
}

variable "access_cidrs" {
  description = "Public egress CIDRs of the operators' network/VPN allowed to call the restricted APIs from outside (e.g. to run terraform)."
  type        = list(string)
  default     = []
}

variable "access_members" {
  description = "Identities allowed to call the restricted APIs from outside, e.g. serviceAccount:<terraform or CI deployer>, group:... ."
  type        = list(string)
  default     = []
}

resource "google_access_context_manager_access_level" "operators" {
  count = length(var.access_cidrs) + length(var.access_members) > 0 ? 1 : 0

  parent = "accessPolicies/${var.access_policy_id}"
  name   = "accessPolicies/${var.access_policy_id}/accessLevels/${var.name}_operators"
  title  = "${var.name} operators"

  basic {
    combining_function = "OR"

    dynamic "conditions" {
      for_each = length(var.access_cidrs) > 0 ? [1] : []
      content {
        ip_subnetworks = var.access_cidrs
      }
    }

    dynamic "conditions" {
      for_each = length(var.access_members) > 0 ? [1] : []
      content {
        members = var.access_members
      }
    }
  }
}

locals {
  perimeter = {
    resources           = ["projects/${var.project_number}"]
    restricted_services = var.restricted_services
    access_levels       = google_access_context_manager_access_level.operators[*].name
  }
}

resource "google_access_context_manager_service_perimeter" "this" {
  parent         = "accessPolicies/${var.access_policy_id}"
  name           = "accessPolicies/${var.access_policy_id}/servicePerimeters/${var.name}"
  title          = var.name
  perimeter_type = "PERIMETER_TYPE_REGULAR"

  # Enforced configuration: present only once `enforce` is on.
  dynamic "status" {
    for_each = var.enforce ? [local.perimeter] : []
    content {
      resources           = status.value.resources
      restricted_services = status.value.restricted_services
      access_levels       = status.value.access_levels
    }
  }

  # Dry-run configuration: always the same as what `enforce` would
  # apply, so switching it on changes nothing the logs have not shown.
  use_explicit_dry_run_spec = true
  spec {
    resources           = local.perimeter.resources
    restricted_services = local.perimeter.restricted_services
    access_levels       = local.perimeter.access_levels
  }
}

output "name" {
  value = google_access_context_manager_service_perimeter.this.name
}
