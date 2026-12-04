# A bucket whose objects cannot be overwritten or deleted until they are
# `retention_days` old — for KYC documents, audit exports and anything
# else a regulator may ask to see exactly as it was written.
#
# `lock_retention` is the point of no return. Unlocked, the retention
# policy still blocks deletes and overwrites, but a project owner can
# shorten or remove it. Locked, nobody can — not an owner, not Google
# support — and the bucket itself cannot be deleted until every object
# has aged out. Locking cannot be undone, so it is off by default and
# is switched on deliberately, per bucket, once the retention period is
# settled.
#
# GCS does not allow object versioning on a bucket with a retention
# policy; it is not needed here, since nothing can be overwritten.

variable "name" {
  description = "Globally unique bucket name."
  type        = string
}

variable "location" {
  description = "An EU region or the EU multi-region."
  type        = string
}

variable "retention_days" {
  type = number
}

variable "lock_retention" {
  description = "Irreversible. See the comment at the top of this file."
  type        = bool
  default     = false
}

variable "project_id" {
  description = "Project to create the bucket in. Null uses the provider's default project."
  type        = string
  default     = null
}

variable "kms_key_name" {
  description = "Cloud KMS key for CMEK (default encryption for new objects). Must be in a location matching the bucket's (a regional key for a regional bucket, the \"europe\" multi-region key for the EU multi-region). Null uses Google-managed encryption."
  type        = string
  default     = null
}

variable "labels" {
  description = "Null sets none (staging's behaviour)."
  type        = map(string)
  default     = null
}

variable "lifecycle_delete_age_days" {
  description = "Delete objects once they are this many days old (never before the retention period ends; GCS enforces that). Null keeps objects forever."
  type        = number
  default     = null
}

resource "google_storage_bucket" "this" {
  project  = var.project_id
  name     = var.name
  location = var.location
  labels   = var.labels

  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  retention_policy {
    retention_period = var.retention_days * 24 * 60 * 60
    is_locked        = var.lock_retention
  }

  dynamic "encryption" {
    for_each = var.kms_key_name == null ? [] : [var.kms_key_name]
    content {
      default_kms_key_name = encryption.value
    }
  }

  dynamic "lifecycle_rule" {
    for_each = var.lifecycle_delete_age_days == null ? [] : [var.lifecycle_delete_age_days]
    content {
      condition {
        age = lifecycle_rule.value
      }
      action {
        type = "Delete"
      }
    }
  }

  lifecycle {
    prevent_destroy = true
  }
}

output "name" {
  value = google_storage_bucket.this.name
}

output "url" {
  value = google_storage_bucket.this.url
}
