# Customer-managed keys. Three key rings, because a Cloud KMS key can
# only encrypt resources in its own location:
#
#   prod-primary  (region)     Cloud SQL, GKE etcd and boot disks,
#                              secrets' primary replicas, Artifact Registry,
#                              and the identity-auth token signing key
#   prod-dr       (dr_region)  DR database replicas, DR secret replicas,
#                              the daily export bucket
#   prod-eu       (europe)     EU multi-region buckets (KYC, statements, audit)
#
# Encryption keys rotate every 90 days (new data uses the new version;
# old versions stay enabled to read old data). Disabling a key makes
# everything encrypted with it unreadable, including backups: that is
# the crypto-shredding lever, and the reason key access is the first
# thing to check in docs/runbooks/disaster-recovery.md.

locals {
  rotation = "7776000s" # 90 days
}

module "kms_primary" {
  source = "../../modules/kms"

  project_id    = module.project.project_id
  location      = var.region
  key_ring_name = "${local.environment}-primary"

  keys = {
    cloudsql = {
      rotation_period = local.rotation
      encrypters      = { cloudsql = local.agent.cloudsql }
    }
    gke-secrets = {
      rotation_period = local.rotation
      encrypters      = { gke = local.agent.gke }
    }
    gke-disks = {
      rotation_period = local.rotation
      encrypters      = { compute = local.agent.compute, gke = local.agent.gke }
    }
    secrets = {
      rotation_period = local.rotation
      encrypters      = { secretmanager = local.agent.secretmanager }
    }
    artifacts = {
      rotation_period = local.rotation
      encrypters      = { artifactregistry = local.agent.artifactregistry }
    }
    # identity-auth's access-token signing key. Asymmetric keys do not
    # rotate automatically; see docs/runbooks/jwt-signing-key-rotation.md.
    # IAM for it is in identities.tf (signer: identity-auth only).
    jwt-signing = {
      purpose          = "ASYMMETRIC_SIGN"
      algorithm        = var.jwt_signing_algorithm
      protection_level = var.jwt_signing_protection_level
    }
    # PII DEKs are wrapped directly by the service's dedicated KMS key.
    # Keep these keys service-scoped so crypto-shredding and IAM remain
    # independently auditable.
    pii-compliance = {
      rotation_period = local.rotation
      encrypters = {
        compliance = "serviceAccount:${local.environment}-compliance@${module.project.project_id}.iam.gserviceaccount.com"
      }
    }
    pii-identity = {
      rotation_period = local.rotation
      encrypters = {
        identity_auth = "serviceAccount:${local.environment}-identity-auth@${module.project.project_id}.iam.gserviceaccount.com"
      }
    }
    pii-recipients = {
      rotation_period = local.rotation
      encrypters = {
        recipients = "serviceAccount:${local.environment}-recipients@${module.project.project_id}.iam.gserviceaccount.com"
      }
    }
    pii-notifications = {
      rotation_period = local.rotation
      encrypters = {
        notifications = "serviceAccount:${local.environment}-notifications@${module.project.project_id}.iam.gserviceaccount.com"
      }
    }
  }
}

module "kms_dr" {
  source = "../../modules/kms"

  project_id    = module.project.project_id
  location      = var.dr_region
  key_ring_name = "${local.environment}-dr"

  keys = {
    cloudsql = {
      rotation_period = local.rotation
      encrypters      = { cloudsql = local.agent.cloudsql }
    }
    secrets = {
      rotation_period = local.rotation
      encrypters      = { secretmanager = local.agent.secretmanager }
    }
    storage = {
      rotation_period = local.rotation
      encrypters      = { storage = local.agent.storage }
    }
  }
}

module "kms_eu" {
  source = "../../modules/kms"

  project_id    = module.project.project_id
  location      = "europe"
  key_ring_name = "${local.environment}-eu"

  keys = {
    storage = {
      rotation_period = local.rotation
      encrypters      = { storage = local.agent.storage }
    }
  }
}

locals {
  # Every secret (database and application) is replicated to the
  # primary and the DR region only, each replica under our key there.
  secret_replicas = {
    (var.region)    = module.kms_primary.key_ids["secrets"]
    (var.dr_region) = module.kms_dr.key_ids["secrets"]
  }
}
