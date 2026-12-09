output "project_number" {
  value = module.project.number
}

output "cluster" {
  value = { name = module.gke.name, location = module.gke.location }
}

output "workload_identities" {
  description = "KSA name -> Google service account email, for the iam.gke.io/gcp-service-account annotations in backend/infra/k8s/overlays/prod."
  value = merge(
    { for s, m in module.identity : s => m.email },
    { for s, m in module.migrate_identity : "${s}-migrate" => m.email },
  )
}

output "database_secrets" {
  description = "Per service, the Secret Manager secrets the prod overlay's ExternalSecrets read."
  value       = { for service, pg in module.postgres : service => pg.secrets }
}

output "app_secrets" {
  description = "Per service, application secrets whose values a human must add (gcloud secrets versions add)."
  value       = { for s, m in module.identity : s => m.app_secret_ids if length(m.app_secret_ids) > 0 }
}

output "dr_replicas" {
  value = { for s, pg in module.postgres : s => pg.dr_replica_name if pg.dr_replica_name != null }
}

output "image_repository" {
  value = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}

output "jwt_signing_key" {
  description = "Cloud KMS key identity-auth signs access tokens with (versions are rotated by hand, see docs/runbooks/jwt-signing-key-rotation.md)."
  value       = module.kms_primary.key_ids["jwt-signing"]
}

output "pii_kms_keys" {
  description = "Dedicated Cloud KMS keys used to wrap each service's PII data-encryption keys."
  value = {
    compliance    = module.kms_primary.key_ids["pii-compliance"]
    identity      = module.kms_primary.key_ids["pii-identity"]
    recipients    = module.kms_primary.key_ids["pii-recipients"]
    notifications = module.kms_primary.key_ids["pii-notifications"]
  }
}

output "api_ip" {
  value = google_compute_global_address.api.address
}

output "cloud_armor_policy" {
  value = module.cloud_armor.name
}

output "db_export_bucket" {
  value = module.db_exports.name
}
