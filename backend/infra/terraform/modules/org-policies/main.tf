# Organisation-policy constraints, set on the project itself.
#
# Ideally these live on the folder or organisation, where a project
# owner cannot loosen them. Setting them here is the most the
# environment can do on its own: it still makes the constraints
# explicit, reviewable and enforced by the platform rather than by
# convention. Applying them needs roles/orgpolicy.policyAdmin, which is
# only grantable at the organisation level (see
# backend/infra/terraform/README.md "Production").

variable "project_id" {
  type = string
}

variable "allowed_locations" {
  description = "Value groups or locations resources may be created in (gcp.resourceLocations)."
  type        = list(string)
  default     = ["in:eu-locations"]
}

variable "cmek_required_services" {
  description = "Services that may only create resources encrypted with a customer-managed key (gcp.restrictNonCmekServices)."
  type        = list(string)
  default     = ["sqladmin.googleapis.com", "storage.googleapis.com", "secretmanager.googleapis.com", "artifactregistry.googleapis.com"]
}

locals {
  # Boolean constraints enforced as-is.
  enforced = toset([
    "sql.restrictPublicIp",                            # no Cloud SQL instance gets a public IP
    "sql.restrictAuthorizedNetworks",                  # nor authorised external networks
    "storage.uniformBucketLevelAccess",                # IAM only, no per-object ACLs
    "storage.publicAccessPrevention",                  # no bucket can be made public
    "iam.disableServiceAccountKeyCreation",            # no long-lived service account keys: Workload Identity only
    "iam.disableServiceAccountKeyUpload",              # nor uploaded ones
    "iam.automaticIamGrantsForDefaultServiceAccounts", # default SAs do not get Editor
    "compute.requireOsLogin",
    "compute.disableSerialPortAccess",
  ])
}

resource "google_org_policy_policy" "enforced" {
  for_each = local.enforced

  name   = "projects/${var.project_id}/policies/${each.key}"
  parent = "projects/${var.project_id}"

  spec {
    rules {
      enforce = "TRUE"
    }
  }
}

# Data residency: nothing can be created outside the EU, whatever the
# Terraform says.
resource "google_org_policy_policy" "resource_locations" {
  name   = "projects/${var.project_id}/policies/gcp.resourceLocations"
  parent = "projects/${var.project_id}"

  spec {
    rules {
      values {
        allowed_values = var.allowed_locations
      }
    }
  }
}

# No VM (GKE nodes included) may have an external IP.
resource "google_org_policy_policy" "vm_external_ip" {
  name   = "projects/${var.project_id}/policies/compute.vmExternalIpAccess"
  parent = "projects/${var.project_id}"

  spec {
    rules {
      deny_all = "TRUE"
    }
  }
}

# Data stores must use our own keys (CMEK), so revoking a key makes the
# data unreadable even to the platform.
resource "google_org_policy_policy" "restrict_non_cmek" {
  count = length(var.cmek_required_services) > 0 ? 1 : 0

  name   = "projects/${var.project_id}/policies/gcp.restrictNonCmekServices"
  parent = "projects/${var.project_id}"

  spec {
    rules {
      values {
        denied_values = var.cmek_required_services
      }
    }
  }
}
