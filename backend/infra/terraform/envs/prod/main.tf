# Production. Everything here is infrastructure Argo CD must never be
# able to touch; the stateless services are deployed by Argo CD from
# backend/infra/k8s/overlays/prod.
#
# Status: written and `terraform validate`d, never planned or applied.
# See backend/infra/terraform/README.md "Production" before running it.
#
# Files:
#   main.tf        the service list, project, organisation policies
#   kms.tf         key rings and keys (CMEK, token signing)
#   network.tf     VPC, Private Service Access, NAT, private GKE
#   databases.tf   a Cloud SQL instance per service (HA, PITR, CMEK)
#   identities.tf  Workload Identity service accounts and their secrets
#   storage.tf     write-once buckets, Artifact Registry
#   dr.tf          daily logical exports to the DR region
#   security.tf    Cloud Armor, Binary Authorization, VPC Service Controls
#   monitoring.tf  ledger invariant and backup alerts

locals {
  environment = "prod"

  labels = {
    environment = "prod"
    system      = "borderless"
    managed-by  = "terraform"
  }

  # THE list of services. Every service that has a DATABASE_URL in
  # backend/infra/k8s/base; identical to services_with_postgres in
  # envs/staging/main.tf (CI compares the two).
  services_with_postgres = [
    "ledger",
    "quotes-fx",
    "compliance",
    "partner-adapters",
    "identity-auth",
    "savings",
    "wallet",
    "recipients",
    "reconciliation",
    "audit",
    "chat",
    "growth",
    "billpay",
    "scheduler",
    "notifications",
    "back-office",
  ]

  # Deployed services without a database of their own.
  services_without_postgres = [
    "transfers",
    "realtime-gateway",
  ]

  services = concat(local.services_with_postgres, local.services_without_postgres)

  # Application secrets per service, short name -> what it holds. Only
  # the containers are created; values are added out of band with
  # `gcloud secrets versions add` (docs/runbooks/disaster-recovery.md
  # lists who may). Database secrets come from modules/service-postgres.
  app_secrets = {
    "identity-auth" = {
      "otp-hmac-secret"     = "HMAC key for OTP hashing, >= 32 random bytes."
      "jwt-private-key-pem" = "Interim Ed25519 PKCS#8 signing key until identity-auth signs through Cloud KMS (docs/runbooks/jwt-signing-key-rotation.md)."
      "pii-kek"             = "Base64 32-byte identity-auth piivault key-encryption key; losing it makes identity PII unreadable."
      "pii-blind-index-key" = "Base64 32-byte identity-auth blind-index key; keep distinct from the KEK and other services."
      "pii-shred-token"     = "Secret token accepted only by identity-auth's internal PII shred endpoint."
    }
    "recipients" = {
      "pii-kek"             = "Base64 32-byte recipients piivault key-encryption key; losing it makes recipient PII unreadable."
      "pii-blind-index-key" = "Base64 32-byte recipients blind-index key; keep distinct from the KEK and other services."
      "pii-shred-token"     = "Secret token accepted only by recipients' internal PII shred endpoint."
    }
    "compliance" = {
      "pii-kek"                    = "Base64 32-byte key that wraps the per-person data keys (piivault). Generate: openssl rand -base64 32. Losing it makes all sealed personal data unreadable; replace it with a Cloud KMS key (piivault.KMSWrapper) before launch."
      "identity-pii-shred-token"   = "Secret token compliance presents to identity-auth's internal PII shred endpoint."
      "recipients-pii-shred-token" = "Secret token compliance presents to recipients' internal PII shred endpoint."
    }
    "notifications" = {
      "pii-blind-index-key" = "Base64 32-byte notifications device-token blind-index key; keep distinct from other services."
      "pii-shred-token"     = "Secret token accepted only by notifications' internal PII shred endpoint."
    }
    "partner-adapters" = {
      for p in var.partners : "partner-${p}-credentials" => "API credentials for partner ${p}, as JSON."
    }
    "transfers" = {
      "temporal-client-cert" = "Temporal Cloud mTLS client certificate and key (PEM) for the prod namespace."
    }
  }

  apis = toset([
    "accesscontextmanager.googleapis.com",
    "artifactregistry.googleapis.com",
    "binaryauthorization.googleapis.com",
    "certificatemanager.googleapis.com",
    "cloudkms.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "cloudscheduler.googleapis.com",
    "compute.googleapis.com",
    "container.googleapis.com",
    "containeranalysis.googleapis.com",
    "containerscanning.googleapis.com",
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",
    "logging.googleapis.com",
    "monitoring.googleapis.com",
    "orgpolicy.googleapis.com",
    "secretmanager.googleapis.com",
    "servicenetworking.googleapis.com",
    "sqladmin.googleapis.com",
    "sts.googleapis.com",
    "workflows.googleapis.com",
  ])
}

module "project" {
  source = "../../modules/project"

  project_id      = var.project_id
  name            = var.project_name
  folder_id       = var.folder_id
  billing_account = var.billing_account
  labels          = local.labels
  apis            = local.apis
}

module "org_policies" {
  source = "../../modules/org-policies"

  project_id = module.project.project_id
}

# Service agents that use the CMEK keys. Cloud SQL, Secret Manager and
# Artifact Registry create theirs lazily, on first use; creating them
# here lets the keys be granted before the first instance, secret or
# repository needs them.
resource "google_project_service_identity" "agents" {
  provider = google-beta
  for_each = toset(["sqladmin.googleapis.com", "secretmanager.googleapis.com", "artifactregistry.googleapis.com"])

  project = module.project.project_id
  service = each.key
}

data "google_storage_project_service_account" "gcs" {
  project = module.project.project_id
}

locals {
  agent = {
    cloudsql         = "serviceAccount:${google_project_service_identity.agents["sqladmin.googleapis.com"].email}"
    secretmanager    = "serviceAccount:${google_project_service_identity.agents["secretmanager.googleapis.com"].email}"
    artifactregistry = "serviceAccount:${google_project_service_identity.agents["artifactregistry.googleapis.com"].email}"
    storage          = "serviceAccount:${data.google_storage_project_service_account.gcs.email_address}"
    gke              = "serviceAccount:service-${module.project.number}@container-engine-robot.iam.gserviceaccount.com"
    compute          = "serviceAccount:service-${module.project.number}@compute-system.iam.gserviceaccount.com"
  }
}
