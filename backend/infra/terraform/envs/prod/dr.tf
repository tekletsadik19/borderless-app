# The last line of defence: a daily logical export (pg_dump-equivalent)
# of every database, in the DR region, under the DR key, write-once.
#
# The layers, from lowest RPO to most independent
# (docs/runbooks/disaster-recovery.md):
#   1. HA standby in a second zone          automatic, RPO 0
#   2. PITR clone                           any second in the last 7 days
#   3. DR replica in dr_region (ledger)     seconds behind, survives region loss
#   4. automated backups, EU multi-region   daily, 30 kept
#   5. these exports, dr_region             daily, independent of Cloud SQL
#                                           backups and of the primary key ring
#
# Layer 5 exists because 2-4 are all Cloud SQL features encrypted with
# Cloud SQL-managed artefacts; an export is a plain file that restores
# into any Postgres 16, anywhere in the EU.

module "db_exports" {
  source = "../../modules/write-once-bucket"

  project_id                = module.project.project_id
  name                      = "${var.project_id}-db-exports"
  location                  = var.dr_region
  retention_days            = var.db_export_retention_days
  lifecycle_delete_age_days = var.db_export_delete_after_days
  kms_key_name              = module.kms_dr.key_ids["storage"]
  labels                    = merge(local.labels, { data = "db-exports" })

  depends_on = [module.kms_dr]
}

# Each instance writes its own export file: its service account may
# create objects, never read, overwrite or delete them.
resource "google_storage_bucket_iam_member" "export_writer" {
  for_each = toset(local.services_with_postgres)

  bucket = module.db_exports.name
  role   = "roles/storage.objectCreator"
  member = "serviceAccount:${module.postgres[each.key].service_account_email}"
}

# The workflow may start exports and nothing else.
resource "google_project_iam_custom_role" "sql_exporter" {
  project     = module.project.project_id
  role_id     = "sqlExporter"
  title       = "Cloud SQL exporter"
  description = "Start exports of Cloud SQL instances and follow the operations."
  permissions = [
    "cloudsql.instances.export",
    "cloudsql.instances.get",
  ]
}

resource "google_service_account" "sql_exporter" {
  project      = module.project.project_id
  account_id   = "${local.environment}-sql-exporter"
  display_name = "Runs the daily Cloud SQL exports (Workflows)"
}

resource "google_project_iam_member" "sql_exporter" {
  for_each = {
    export = google_project_iam_custom_role.sql_exporter.id
    logs   = "roles/logging.logWriter"
  }

  project = module.project.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.sql_exporter.email}"
}

resource "google_workflows_workflow" "sql_export" {
  project         = module.project.project_id
  name            = "${local.environment}-sql-export"
  region          = var.region
  description     = "Daily logical export of every database to the DR-region bucket."
  service_account = google_service_account.sql_exporter.id
  call_log_level  = "LOG_ERRORS_ONLY"
  source_contents = file("${path.module}/workflows/sql-export.yaml")
}

resource "google_service_account" "scheduler" {
  project      = module.project.project_id
  account_id   = "${local.environment}-scheduler"
  display_name = "Starts scheduled workflows"
}

resource "google_project_iam_member" "scheduler_invoker" {
  project = module.project.project_id
  role    = "roles/workflows.invoker"
  member  = "serviceAccount:${google_service_account.scheduler.email}"
}

resource "google_cloud_scheduler_job" "sql_export" {
  project     = module.project.project_id
  name        = "${local.environment}-sql-export"
  region      = var.region
  description = "Starts the daily database export (after the 02:00 automated backups)."
  schedule    = "30 3 * * *"
  time_zone   = "Etc/UTC"

  retry_config {
    retry_count = 3
  }

  http_target {
    http_method = "POST"
    uri         = "https://workflowexecutions.googleapis.com/v1/${google_workflows_workflow.sql_export.id}/executions"
    body = base64encode(jsonencode({
      argument = jsonencode({
        bucket  = module.db_exports.name
        targets = [for s in local.services_with_postgres : { instance = module.postgres[s].instance_name, database = module.postgres[s].database_name }]
      })
    }))
    headers = { "Content-Type" = "application/json" }

    oauth_token {
      service_account_email = google_service_account.scheduler.email
      scope                 = "https://www.googleapis.com/auth/cloud-platform"
    }
  }
}
