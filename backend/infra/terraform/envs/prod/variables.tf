# Inputs a human provides (see terraform.tfvars.example and
# backend/infra/terraform/README.md "Production"). Nothing here has a
# default that could be mistaken for a real production value.

variable "project_id" {
  description = "Globally unique id for the production project (created by this configuration), e.g. borderless-prod-eu."
  type        = string
}

variable "project_name" {
  type    = string
  default = "Borderless Production"
}

variable "folder_id" {
  description = "Numeric id of the folder the production project lives in (organisation policies there apply too)."
  type        = string
}

variable "billing_account" {
  description = "Billing account id, XXXXXX-XXXXXX-XXXXXX."
  type        = string
}

variable "region" {
  description = "Primary region. Frankfurt, next to the Temporal Cloud namespace."
  type        = string
  default     = "europe-west3"

  validation {
    condition     = startswith(var.region, "europe-")
    error_message = "Borderless data stays in the EU: region must be a europe-* region."
  }
}

variable "dr_region" {
  description = "Disaster-recovery region: DR database replicas, daily exports, secret replicas. Must differ from region and stay in the EU."
  type        = string
  default     = "europe-west1"

  validation {
    condition     = startswith(var.dr_region, "europe-")
    error_message = "Borderless data stays in the EU: dr_region must be a europe-* region."
  }
}

variable "master_authorized_networks" {
  description = "Internal CIDRs (bastion subnet, Cloud VPN/Interconnect range) allowed to reach the private GKE control plane, name -> CIDR."
  type        = map(string)

  validation {
    condition = length(var.master_authorized_networks) > 0 && alltrue([
      for cidr in values(var.master_authorized_networks) :
      can(regex("^(10\\.|172\\.(1[6-9]|2[0-9]|3[01])\\.|192\\.168\\.)", cidr))
    ])
    error_message = "The control-plane endpoint is private: give at least one RFC 1918 range, never a public one."
  }
}

variable "api_domain" {
  description = "Public hostname of the API (e.g. api.example.eu); gets a Google-managed certificate and a global IP for the future api-gateway."
  type        = string
}

# --- VPC Service Controls (organisation-level; optional until an org exists) ---

variable "vpc_sc_access_policy_id" {
  description = "Access Context Manager policy id of the organisation. Null skips the perimeter (it cannot exist without an organisation)."
  type        = string
  default     = null
}

variable "vpc_sc_enforce" {
  description = "false: dry run (violations logged only). Switch to true once the dry-run logs are clean."
  type        = bool
  default     = false
}

variable "vpc_sc_access_cidrs" {
  description = "Operators' public egress CIDRs allowed to use the protected APIs from outside the perimeter."
  type        = list(string)
  default     = []
}

variable "vpc_sc_access_members" {
  description = "Identities allowed to use the protected APIs from outside the perimeter (the Terraform/deploy service account, an admin group)."
  type        = list(string)
  default     = []
}

# --- Rollout switches: start safe, tighten after observing ---

variable "binauthz_enforce" {
  description = "false: Binary Authorization only logs images it would refuse. true: refuses them."
  type        = bool
  default     = false
}

variable "binauthz_allowed_image_patterns" {
  description = "Images admitted besides the production Artifact Registry repository (e.g. the External Secrets Operator and Argo CD images, ideally mirrored into the repository instead)."
  type        = list(string)
  default     = []
}

variable "cloud_armor_preview" {
  description = "true: WAF and rate-limit rules only log. Turn off once the logs show no false positives."
  type        = bool
  default     = true
}

# --- Databases ---

variable "db_tier" {
  description = "Default Cloud SQL machine tier."
  type        = string
  default     = "db-custom-2-7680"
}

variable "db_tier_overrides" {
  description = "Per-service tier, service -> tier (e.g. a bigger ledger)."
  type        = map(string)
  default     = {}
}

variable "db_instance_name_overrides" {
  description = "service -> instance name, to adopt an instance restored during disaster recovery (docs/runbooks/disaster-recovery.md \"Make it permanent\"). Empty in normal operation."
  type        = map(string)
  default     = {}
}

variable "db_backup_location" {
  description = "Where automated Cloud SQL backups are stored: the EU multi-region by default, so they survive the loss of the primary region."
  type        = string
  default     = "eu"
}

variable "dr_replica_services" {
  description = "Services that get a continuously replicated read replica in dr_region (promoted only during a regional disaster). The ledger is the system of record."
  type        = list(string)
  default     = ["ledger"]
}

# --- Keys ---

variable "jwt_signing_algorithm" {
  description = "Cloud KMS algorithm of the identity-auth token signing key. EC_SIGN_ED25519 keeps today's EdDSA tokens; EC_SIGN_P256_SHA256 (ES256) is the HSM-capable alternative."
  type        = string
  default     = "EC_SIGN_ED25519"
}

variable "jwt_signing_protection_level" {
  description = "Cloud KMS offers Ed25519 in SOFTWARE only. Use HSM together with EC_SIGN_P256_SHA256."
  type        = string
  default     = "SOFTWARE"
}

# --- Data retention (placeholders until compliance decides; buckets stay unlocked) ---

variable "kyc_retention_days" {
  type    = number
  default = 5 * 365
}

variable "statements_retention_days" {
  type    = number
  default = 10 * 365
}

variable "audit_retention_days" {
  type    = number
  default = 5 * 365
}

variable "db_export_retention_days" {
  description = "Daily logical exports in dr_region cannot be deleted for this long, and are deleted after db_export_delete_after_days."
  type        = number
  default     = 35
}

variable "db_export_delete_after_days" {
  type    = number
  default = 400
}

# --- Operations ---

variable "alert_notification_channels" {
  description = "Cloud Monitoring notification channel ids (on-call) for the ledger invariant and backup alerts."
  type        = list(string)
  default     = []
}

variable "partners" {
  description = "Partners whose API credentials partner-adapters will hold (a Secret Manager secret each, values added out of band)."
  type        = list(string)
  default     = ["telebirr", "mpesa", "kacha", "yaya", "cbebirr", "bank", "sepa"]
}
