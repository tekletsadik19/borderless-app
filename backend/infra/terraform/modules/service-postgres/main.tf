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

locals {
  # Postgres identifiers: quotes-fx -> quotes_fx, matching the database
  # names local dev already uses (backend/infra/k8s/overlays/dev/postgres.yaml).
  db_name = replace(var.service, "-", "_")
}

resource "google_sql_database_instance" "this" {
  name             = "${var.environment}-${var.service}"
  region           = var.region
  database_version = "POSTGRES_16"

  # Terraform refuses to destroy it...
  deletion_protection = true

  settings {
    tier              = var.tier
    availability_type = var.high_availability ? "REGIONAL" : "ZONAL"
    disk_autoresize   = true

    # ...and so does the Cloud SQL API, whoever calls it.
    deletion_protection_enabled = true

    ip_configuration {
      ipv4_enabled    = false # private IP only
      private_network = var.network
      ssl_mode        = "ENCRYPTED_ONLY"
    }

    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
      transaction_log_retention_days = var.pitr_days
      start_time                     = "02:00"

      backup_retention_settings {
        retained_backups = 30
      }
    }
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_sql_database" "this" {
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

  secret_id = "${var.environment}-${var.service}-${each.key}"

  replication {
    user_managed {
      replicas {
        location = var.region # stays in the EU, never replicated globally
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

output "runtime_role" {
  description = "The runtime login the migration Job creates; must equal RUNTIME_DB_ROLE."
  value       = local.runtime_role
}
