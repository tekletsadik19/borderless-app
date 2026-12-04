# One Cloud KMS key ring and its keys.
#
# Key rings and keys cannot be deleted in Cloud KMS (only their key
# versions can be destroyed), so prevent_destroy is set on keys: a
# `terraform destroy` that "removed" a key would in reality only make
# Terraform forget it, while destroying versions would make every
# backup encrypted with them unreadable.
#
# Symmetric keys rotate automatically (rotation_period); old versions
# stay enabled so existing data stays readable. Asymmetric signing keys
# cannot rotate automatically: their rotation is a documented manual
# procedure (docs/runbooks/jwt-signing-key-rotation.md).

variable "project_id" {
  type = string
}

variable "location" {
  description = "An EU region (europe-west3) or the europe multi-region."
  type        = string

  validation {
    condition     = startswith(var.location, "europe")
    error_message = "Keys stay in the EU: location must be europe or a europe-* region."
  }
}

variable "key_ring_name" {
  type = string
}

variable "keys" {
  description = <<-EOT
    Keys to create, name -> settings:
      purpose          ENCRYPT_DECRYPT (default) or ASYMMETRIC_SIGN
      algorithm        default GOOGLE_SYMMETRIC_ENCRYPTION
      protection_level SOFTWARE or HSM (default HSM)
      rotation_period  symmetric keys only, e.g. "7776000s" (90 days)
      encrypters       label -> member allowed to encrypt and decrypt (service agents)
      signers          label -> member allowed to sign (ASYMMETRIC_SIGN only)
      public_key_viewers label -> member allowed to read the public key
    Members are keyed by a static label (e.g. "cloudsql") because their
    emails are often unknown until apply, and for_each keys must be known
    at plan time.
  EOT
  type = map(object({
    purpose            = optional(string, "ENCRYPT_DECRYPT")
    algorithm          = optional(string, "GOOGLE_SYMMETRIC_ENCRYPTION")
    protection_level   = optional(string, "HSM")
    rotation_period    = optional(string)
    encrypters         = optional(map(string), {})
    signers            = optional(map(string), {})
    public_key_viewers = optional(map(string), {})
  }))
}

resource "google_kms_key_ring" "this" {
  project  = var.project_id
  name     = var.key_ring_name
  location = var.location
}

resource "google_kms_crypto_key" "this" {
  for_each = var.keys

  name            = each.key
  key_ring        = google_kms_key_ring.this.id
  purpose         = each.value.purpose
  rotation_period = each.value.purpose == "ENCRYPT_DECRYPT" ? each.value.rotation_period : null

  # A destroyed version is unrecoverable after this window; 30 days is
  # the longest Cloud KMS allows, giving time to notice a mistake.
  destroy_scheduled_duration = "2592000s"

  version_template {
    algorithm        = each.value.algorithm
    protection_level = each.value.protection_level
  }

  lifecycle {
    prevent_destroy = true

    precondition {
      condition     = each.value.purpose != "ENCRYPT_DECRYPT" || each.value.rotation_period != null
      error_message = "Encryption keys must rotate: set rotation_period."
    }
  }
}

locals {
  encrypter_bindings = merge([
    for key, cfg in var.keys : { for label, m in cfg.encrypters : "${key}/${label}" => { key = key, member = m } }
  ]...)
  signer_bindings = merge([
    for key, cfg in var.keys : { for label, m in cfg.signers : "${key}/${label}" => { key = key, member = m } }
  ]...)
  viewer_bindings = merge([
    for key, cfg in var.keys : { for label, m in cfg.public_key_viewers : "${key}/${label}" => { key = key, member = m } }
  ]...)
}

resource "google_kms_crypto_key_iam_member" "encrypter" {
  for_each = local.encrypter_bindings

  crypto_key_id = google_kms_crypto_key.this[each.value.key].id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = each.value.member
}

resource "google_kms_crypto_key_iam_member" "signer" {
  for_each = local.signer_bindings

  crypto_key_id = google_kms_crypto_key.this[each.value.key].id
  role          = "roles/cloudkms.signer"
  member        = each.value.member
}

resource "google_kms_crypto_key_iam_member" "public_key_viewer" {
  for_each = local.viewer_bindings

  crypto_key_id = google_kms_crypto_key.this[each.value.key].id
  role          = "roles/cloudkms.publicKeyViewer"
  member        = each.value.member
}

output "key_ids" {
  description = "Key name -> full resource id (projects/.../cryptoKeys/<name>)."
  value       = { for k, v in google_kms_crypto_key.this : k => v.id }
}

output "key_ring_id" {
  value = google_kms_key_ring.this.id
}
