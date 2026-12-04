# A Cloud SQL instance per service, the same module staging uses, with
# every production switch on:
#
#   HA              REGIONAL: synchronous standby in a second zone,
#                   automatic failover
#   private IP only from the Private Service Access range; TLS required
#   PITR            7 days of WAL: restore to any second (RPO for the
#                   ledger: minutes, see docs/runbooks/disaster-recovery.md)
#   backups         daily, 30 kept, stored in the EU multi-region so a
#                   regional outage does not take them too
#   DR replica      for the services in var.dr_replica_services, a
#                   continuously replicated replica in dr_region
#   CMEK            our key, in our key ring
#   deletion        blocked in Terraform and in the Cloud SQL API

locals {
  # CIS PostgreSQL benchmark flags for Cloud SQL, plus pgAudit for DDL
  # and role changes (who changed the schema or a grant, and when).
  db_flags = {
    "log_checkpoints"            = "on"
    "log_connections"            = "on"
    "log_disconnections"         = "on"
    "log_lock_waits"             = "on"
    "log_min_error_statement"    = "error"
    "log_temp_files"             = "0"
    "log_min_duration_statement" = "-1"
    "cloudsql.enable_pgaudit"    = "on"
    "pgaudit.log"                = "ddl,role"
  }
}

module "postgres" {
  source   = "../../modules/service-postgres"
  for_each = toset(local.services_with_postgres)

  project_id    = module.project.project_id
  service       = each.key
  environment   = local.environment
  instance_name = lookup(var.db_instance_name_overrides, each.key, null)
  region        = var.region
  network       = module.network.network_id

  edition             = "ENTERPRISE"
  tier                = lookup(var.db_tier_overrides, each.key, var.db_tier)
  high_availability   = true
  pitr_days           = 7
  retained_backups    = 30
  backup_location     = var.db_backup_location
  encryption_key_name = module.kms_primary.key_ids["cloudsql"]
  allocated_ip_range  = module.network.psa_range_name
  database_flags      = local.db_flags
  query_insights      = true
  maintenance_window  = { day = 7, hour = 2 } # Sunday 02:00 UTC
  secret_replicas     = local.secret_replicas
  labels              = merge(local.labels, { service = each.key })

  dr_replica = contains(var.dr_replica_services, each.key) ? {
    region              = var.dr_region
    encryption_key_name = module.kms_dr.key_ids["cloudsql"]
  } : null

  depends_on = [module.kms_primary, module.kms_dr]
}
