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

resource "random_password" "app" {
  length  = 32
  special = false # goes into a URL; avoid characters that need escaping
}

resource "google_sql_user" "app" {
  name     = local.db_name
  instance = google_sql_database_instance.this.name
  password = random_password.app.result
}

# The DSN the service reads as DATABASE_URL. It lives only in Secret
# Manager (and in Terraform state, which is why the state bucket must be
# private and encrypted); the cluster syncs it into the Kubernetes
# Secret `<service>-db`, key `url`, that
# backend/infra/k8s/overlays/staging expects.
resource "google_secret_manager_secret" "database_url" {
  secret_id = "${var.environment}-${var.service}-db-url"

  replication {
    user_managed {
      replicas {
        location = var.region # stays in the EU, never replicated globally
      }
    }
  }
}

resource "google_secret_manager_secret_version" "database_url" {
  secret = google_secret_manager_secret.database_url.id
  secret_data = format(
    "postgres://%s:%s@%s:5432/%s?sslmode=require",
    google_sql_user.app.name,
    random_password.app.result,
    google_sql_database_instance.this.private_ip_address,
    google_sql_database.this.name,
  )
}

output "instance_name" {
  value = google_sql_database_instance.this.name
}

output "database_url_secret" {
  description = "Secret Manager secret id holding the service's DATABASE_URL."
  value       = google_secret_manager_secret.database_url.secret_id
}
