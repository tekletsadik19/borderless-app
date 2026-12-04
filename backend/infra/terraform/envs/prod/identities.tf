# Workload Identity: one Google service account per Kubernetes service
# account, each allowed to read only its own secrets.
#
#   prod-<service>          runs the service's pods (KSA <service>).
#                           Reads: its runtime DSN (db-url) and its own
#                           application secrets. cloudsql.client on its
#                           own instance only.
#   prod-<service>-migrate  runs the PreSync migration Job (KSA
#                           <service>-migrate). Reads: the owner DSN and
#                           the runtime login's password. A compromised
#                           service pod therefore cannot obtain the
#                           credentials that change its schema.
#
# The External Secrets Operator reads each secret *as* these accounts
# (one SecretStore per KSA, backend/infra/k8s/overlays/prod/external-secrets.yaml),
# so the operator itself holds no Google permissions at all.

module "identity" {
  source   = "../../modules/service-identity"
  for_each = toset(local.services)

  project_id    = module.project.project_id
  environment   = local.environment
  name          = each.key
  workload_pool = module.gke.workload_pool

  readable_secrets = contains(local.services_with_postgres, each.key) ? {
    db-url = module.postgres[each.key].secret_ids["db-url"]
  } : {}

  app_secrets       = lookup(local.app_secrets, each.key, {})
  secret_replicas   = local.secret_replicas
  cloudsql_instance = contains(local.services_with_postgres, each.key) ? module.postgres[each.key].instance_name : null
  labels            = local.labels
}

module "migrate_identity" {
  source   = "../../modules/service-identity"
  for_each = toset(local.services_with_postgres)

  project_id    = module.project.project_id
  environment   = local.environment
  name          = "${each.key}-migrate"
  workload_pool = module.gke.workload_pool

  readable_secrets = {
    db-owner-url        = module.postgres[each.key].secret_ids["db-owner-url"]
    db-runtime-password = module.postgres[each.key].secret_ids["db-runtime-password"]
  }

  secret_replicas   = local.secret_replicas
  cloudsql_instance = module.postgres[each.key].instance_name
  labels            = local.labels
}

# Only identity-auth can sign tokens, and only it reads the public key
# (it serves the JWKS). Nobody, including identity-auth, can export the
# private key: it never leaves Cloud KMS.
resource "google_kms_crypto_key_iam_member" "jwt_signer" {
  crypto_key_id = module.kms_primary.key_ids["jwt-signing"]
  role          = "roles/cloudkms.signerVerifier"
  member        = module.identity["identity-auth"].member
}

resource "google_kms_crypto_key_iam_member" "jwt_public_key_viewer" {
  crypto_key_id = module.kms_primary.key_ids["jwt-signing"]
  role          = "roles/cloudkms.publicKeyViewer"
  member        = module.identity["identity-auth"].member
}
