# --- Edge: the future api-gateway ---------------------------------------
#
# The api-gateway service does not exist yet. What it will need at the
# edge is created now so that its ingress only has to reference names:
# a global IP, a Google-managed certificate for var.api_domain, and the
# Cloud Armor policy (GCPBackendPolicy securityPolicy: prod-edge).

module "cloud_armor" {
  source = "../../modules/cloud-armor"

  project_id = module.project.project_id
  name       = "${local.environment}-edge"
  preview    = var.cloud_armor_preview
}

resource "google_compute_global_address" "api" {
  project = module.project.project_id
  name    = "${local.environment}-api"
}

resource "google_compute_managed_ssl_certificate" "api" {
  project = module.project.project_id
  name    = "${local.environment}-api"

  managed {
    domains = [var.api_domain]
  }
}

# --- Binary Authorization ----------------------------------------------
#
# The cluster evaluates every pod against this policy. Admitted: images
# from the production Artifact Registry repository (which only the
# promotion step writes to), Google's own GKE system images, and any
# explicitly listed patterns. Everything else is refused once
# binauthz_enforce is on; until then refusals are only logged
# (DRYRUN_AUDIT_LOG_ONLY), which shows what enforcing would break.
#
# Next step (not here): require an attestation created by CI for each
# digest it built, instead of trusting the repository path alone.

resource "google_binary_authorization_policy" "this" {
  project                       = module.project.project_id
  global_policy_evaluation_mode = "ENABLE" # admit Google-maintained system images

  admission_whitelist_patterns {
    name_pattern = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}/**"
  }

  dynamic "admission_whitelist_patterns" {
    for_each = var.binauthz_allowed_image_patterns
    content {
      name_pattern = admission_whitelist_patterns.value
    }
  }

  default_admission_rule {
    evaluation_mode  = "ALWAYS_DENY"
    enforcement_mode = var.binauthz_enforce ? "ENFORCED_BLOCK_AND_AUDIT_LOG" : "DRYRUN_AUDIT_LOG_ONLY"
  }
}

# --- VPC Service Controls ----------------------------------------------
#
# Needs an organisation (the access policy lives there). Skipped until
# var.vpc_sc_access_policy_id is set; starts as a dry run.

module "vpc_sc" {
  source = "../../modules/vpc-sc"
  count  = var.vpc_sc_access_policy_id == null ? 0 : 1

  access_policy_id = var.vpc_sc_access_policy_id
  name             = "borderless_${local.environment}"
  project_number   = module.project.number
  enforce          = var.vpc_sc_enforce
  access_cidrs     = var.vpc_sc_access_cidrs
  access_members   = var.vpc_sc_access_members
}
