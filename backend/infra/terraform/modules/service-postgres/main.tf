# One Postgres instance, one database and one login for one service.
#
# A service only ever holds credentials for its own instance, so a
# compromised service cannot read or write another service's data.
# The instance is recoverable to any second inside the retention window
# (point-in-time recovery) and cannot be deleted by a stray `terraform
# destroy` or console click.

variable "service" {
  description = "Service name as used in backend/services, e.g. \"quotes-fx\"."
  type        = string
}

variable "environment" {
  type = string
}

variable "region" {
  type = string
}

variable "network" {
  description = "Self link of the VPC the instance gets its private IP on. Must already have private services access configured."
  type        = string
}

variable "tier" {
  type    = string
  default = "db-custom-1-3840"
}

variable "high_availability" {
  description = "Regional (two-zone) instance. On for production."
  type        = bool
  default     = false
}

variable "pitr_days" {
  description = "How many days back the instance can be restored to any point in time (1-7 on Enterprise edition)."
  type        = number
  default     = 7
}

# ---------------------------------------------------------------------------
# Optional hardening, all off by default so staging plans exactly as before.
# Production (envs/prod) turns them on.
# ---------------------------------------------------------------------------

variable "project_id" {
  description = "Project to create everything in. Null uses the provider's default project (what staging does)."
  type        = string
  default     = null
}

variable "instance_name" {
  description = "Instance name. Null means <environment>-<service>. Set after a disaster recovery, to adopt the restored instance (docs/runbooks/disaster-recovery.md)."
  type        = string
  default     = null
}

variable "edition" {
  description = "Cloud SQL edition (ENTERPRISE or ENTERPRISE_PLUS). Null leaves the API default."
  type        = string
  default     = null
}

variable "encryption_key_name" {
  description = "Cloud KMS crypto key (same region as the instance) for CMEK. Null uses Google-managed encryption. Cannot be changed after creation."
  type        = string
  default     = null
}

variable "allocated_ip_range" {
  description = "Name of the private services access range to take the instance's IP from. Null lets Cloud SQL pick any allocated range."
  type        = string
  default     = null
}

variable "retained_backups" {
  description = "How many automated daily backups to keep."
  type        = number
  default     = 30
}

variable "backup_location" {
  description = "Where automated backups are stored (a region or multi-region, e.g. eu). Null leaves the Cloud SQL default: the multi-region nearest the instance."
  type        = string
  default     = null

  validation {
    condition     = var.backup_location == null || can(regex("^(eu|europe-[a-z]+[0-9]+)$", var.backup_location))
    error_message = "Backups stay in the EU: backup_location must be eu or a europe-* region."
  }
}

variable "database_flags" {
  description = "Postgres flags, name -> value (e.g. pgaudit, connection logging)."
  type        = map(string)
  default     = {}
}

variable "query_insights" {
  description = "Turn on Query Insights (query plans and statistics, no query parameters)."
  type        = bool
  default     = false
}

variable "maintenance_window" {
  description = "Weekly maintenance window: day 1-7 (Mon-Sun) and hour 0-23 UTC. Null leaves it to Cloud SQL."
  type = object({
    day  = number
    hour = number
  })
  default = null
}

variable "labels" {
  description = "Null sets none (staging's behaviour)."
  type        = map(string)
  default     = null
}

variable "secret_replicas" {
  description = "Secret Manager replica locations for this service's database secrets, location -> CMEK key in that location (null for Google-managed). Null keeps one replica in var.region."
  type        = map(string)
  default     = null
}

variable "dr_replica" {
  description = "Optional cross-region read replica for disaster recovery, promoted only by a human following docs/runbooks/disaster-recovery.md. Region must be in the EU; the CMEK key (if the primary uses one) must be in that region."
  type = object({
    region              = string
    tier                = optional(string)
    encryption_key_name = optional(string)
  })
  default = null

  validation {
    condition     = var.dr_replica == null || startswith(try(var.dr_replica.region, ""), "europe-")
    error_message = "The DR replica stays in the EU: region must be a europe-* region."
  }
}

locals {
  # Postgres identifiers: quotes-fx -> quotes_fx, matching the database
  # names local dev already uses (backend/infra/k8s/overlays/dev/postgres.yaml).
  db_name = replace(var.service, "-", "_")
}

resource "google_sql_database_instance" "this" {
  project             = var.project_id
  name                = coalesce(var.instance_name, "${var.environment}-${var.service}")
  region              = var.region
  database_version    = "POSTGRES_16"
  encryption_key_name = var.encryption_key_name

  # Terraform refuses to destroy it...
  deletion_protection = true

  settings {
    tier              = var.tier
    edition           = var.edition
    availability_type = var.high_availability ? "REGIONAL" : "ZONAL"
    disk_autoresize   = true
    user_labels       = var.labels

    # ...and so does the Cloud SQL API, whoever calls it.
    deletion_protection_enabled = true

    ip_configuration {
      ipv4_enabled       = false # private IP only
      private_network    = var.network
      allocated_ip_range = var.allocated_ip_range
      ssl_mode           = "ENCRYPTED_ONLY"
    }

    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
      transaction_log_retention_days = var.pitr_days
      start_time                     = "02:00"
      location                       = var.backup_location

      backup_retention_settings {
        retained_backups = var.retained_backups
      }
    }

    dynamic "database_flags" {
      for_each = var.database_flags
      content {
        name  = database_flags.key
        value = database_flags.value
      }
    }

    dynamic "insights_config" {
      for_each = var.query_insights ? [1] : []
      content {
        query_insights_enabled  = true
        record_application_tags = true
        record_client_address   = false
      }
    }

    dynamic "maintenance_window" {
      for_each = var.maintenance_window == null ? [] : [var.maintenance_window]
      content {
        day          = maintenance_window.value.day
        hour         = maintenance_window.value.hour
        update_track = "stable"
      }
    }
  }

  lifecycle {
    prevent_destroy = true
  }
}

# A read replica in another EU region: the instance to promote if the
# primary region is lost (docs/runbooks/disaster-recovery.md). It
# replays the primary continuously, so it is also the lowest-RPO copy
# outside the primary region.
resource "google_sql_database_instance" "dr_replica" {
  count = var.dr_replica == null ? 0 : 1

  project              = var.project_id
  name                 = "${google_sql_database_instance.this.name}-dr"
  region               = var.dr_replica.region
  database_version     = google_sql_database_instance.this.database_version
  master_instance_name = google_sql_database_instance.this.name
  encryption_key_name  = var.dr_replica.encryption_key_name

  deletion_protection = true

  replica_configuration {
    failover_target = false
  }

  lifecycle {
    prevent_destroy = true

    precondition {
      condition     = var.encryption_key_name == null || try(var.dr_replica.encryption_key_name, null) != null
      error_message = "The primary uses CMEK, so the DR replica needs a key of its own in its region (dr_replica.encryption_key_name)."
    }
  }

  settings {
    tier              = coalesce(var.dr_replica.tier, var.tier)
    edition           = var.edition
    availability_type = "ZONAL" # promoted replicas can be made REGIONAL afterwards
    disk_autoresize   = true
    user_labels       = merge(var.labels == null ? {} : var.labels, { role = "dr-replica" })

    deletion_protection_enabled = true

    ip_configuration {
      ipv4_enabled       = false
      private_network    = var.network
      allocated_ip_range = var.allocated_ip_range
      ssl_mode           = "ENCRYPTED_ONLY"
    }

    dynamic "database_flags" {
      for_each = var.database_flags
      content {
        name  = database_flags.key
        value = database_flags.value
      }
    }
  }
}

resource "google_sql_database" "this" {
  project  = var.project_id
  name     = local.db_name
  instance = google_sql_database_instance.this.name
}

# Two logins per service, deliberately different:
#
#   owner   created here. Cloud SQL makes every login created through its API
#           a member of cloudsqlsuperuser, which is what lets it create the
#           schema and the runtime role. Only the migration Job uses it.
#   runtime NOT created here. The migration Job creates it (libs/pgaccess) as
#           a plain login with SELECT/INSERT and UPDATE on a few tables.
#           A login made through the API would arrive with cloudsqlsuperuser
#           membership and could do far more than that. Terraform only
#           generates its password.
#
# So a running service holds credentials that can neither change its
# schema nor rewrite its append-only records.

resource "random_password" "owner" {
  length  = 32
  special = false # goes into a URL; avoid characters that need escaping
}

resource "random_password" "runtime" {
  length  = 32
  special = false
}

resource "google_sql_user" "owner" {
  project  = var.project_id
  name     = "${local.db_name}_owner"
  instance = google_sql_database_instance.this.name
  password = random_password.owner.result
}

locals {
  # Must match RUNTIME_DB_ROLE in backend/infra/k8s/overlays/staging/migrations.yaml.
  runtime_role = "${local.db_name}_app"

  dsn_host_and_db = format("%s:5432/%s?sslmode=require",
    google_sql_database_instance.this.private_ip_address,
    google_sql_database.this.name,
  )

  # secret id -> value. Secrets live only in Secret Manager (and in
  # Terraform state, which is why the state bucket must be private); the
  # cluster syncs them into the Kubernetes Secrets that
  # backend/infra/k8s/overlays/staging expects:
  #   db-url                  -> <service>-db                  key `url`
  #   db-owner-url            -> <service>-db-owner            key `url`
  #   db-runtime-password     -> <service>-db-runtime-password key `password`
  secrets = {
    "db-url"              = format("postgres://%s:%s@%s", local.runtime_role, random_password.runtime.result, local.dsn_host_and_db)
    "db-owner-url"        = format("postgres://%s:%s@%s", google_sql_user.owner.name, random_password.owner.result, local.dsn_host_and_db)
    "db-runtime-password" = random_password.runtime.result
  }
}

resource "google_secret_manager_secret" "this" {
  for_each = local.secrets

  project   = var.project_id
  secret_id = "${var.environment}-${var.service}-${each.key}"
  labels    = var.labels

  replication {
    user_managed {
      # Stays in the EU, never replicated globally.
      dynamic "replicas" {
        for_each = coalesce(var.secret_replicas, { (var.region) = null })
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

resource "google_secret_manager_secret_version" "this" {
  for_each = local.secrets

  secret      = google_secret_manager_secret.this[each.key].id
  secret_data = each.value
}

output "instance_name" {
  value = google_sql_database_instance.this.name
}

output "secrets" {
  description = "Secret Manager secret ids: db-url (runtime DSN), db-owner-url (migration Job) and db-runtime-password."
  value       = { for k, v in google_secret_manager_secret.this : k => v.secret_id }
}

output "secret_ids" {
  description = "Full resource ids of the database secrets (projects/<p>/secrets/<id>), for IAM bindings."
  value       = { for k, v in google_secret_manager_secret.this : k => v.id }
}

output "connection_name" {
  value = google_sql_database_instance.this.connection_name
}

output "dr_replica_name" {
  value = try(google_sql_database_instance.dr_replica[0].name, null)
}

output "runtime_role" {
  description = "The runtime login the migration Job creates; must equal RUNTIME_DB_ROLE."
  value       = local.runtime_role
}

output "service_account_email" {
  description = "The instance's own service account. It writes exports to Cloud Storage, so it needs objectCreator on the export bucket."
  value       = google_sql_database_instance.this.service_account_email_address
}

output "database_name" {
  value = google_sql_database.this.name
}
