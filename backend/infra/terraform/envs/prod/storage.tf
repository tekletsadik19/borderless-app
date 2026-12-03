# Write-once buckets in the EU multi-region: objects survive the loss
# of any single region, cannot be overwritten or deleted before their
# retention period ends, and are encrypted with our key.
#
# Retention periods are placeholders pending a compliance decision;
# every bucket stays unlocked (lock_retention = false) until then,
# because locking is irreversible (modules/write-once-bucket).

module "kyc_documents" {
  source = "../../modules/write-once-bucket"

  project_id     = module.project.project_id
  name           = "${var.project_id}-kyc-documents"
  location       = "EU"
  retention_days = var.kyc_retention_days
  kms_key_name   = module.kms_eu.key_ids["storage"]
  labels         = merge(local.labels, { data = "kyc" })

  depends_on = [module.kms_eu]
}

module "statements" {
  source = "../../modules/write-once-bucket"

  project_id     = module.project.project_id
  name           = "${var.project_id}-statements"
  location       = "EU"
  retention_days = var.statements_retention_days
  kms_key_name   = module.kms_eu.key_ids["storage"]
  labels         = merge(local.labels, { data = "statements" })

  depends_on = [module.kms_eu]
}

module "audit_exports" {
  source = "../../modules/write-once-bucket"

  project_id     = module.project.project_id
  name           = "${var.project_id}-audit-exports"
  location       = "EU"
  retention_days = var.audit_retention_days
  kms_key_name   = module.kms_eu.key_ids["storage"]
  labels         = merge(local.labels, { data = "audit" })

  depends_on = [module.kms_eu]
}

# Production images. Tags are immutable, so a digest the promotion step
# (#84) pins can never be re-pointed; CMEK like every other data store.
resource "google_artifact_registry_repository" "images" {
  project       = module.project.project_id
  location      = var.region
  repository_id = "borderless"
  format        = "DOCKER"
  description   = "Production service images, referenced by digest only."
  kms_key_name  = module.kms_primary.key_ids["artifacts"]

  docker_config {
    immutable_tags = true
  }

  depends_on = [module.kms_primary]
}
