# The public entry point for the apps (#51): the global IP, a
# Google-managed certificate for var.api_domain, and the Cloud Armor
# policy that the GKE Gateway in backend/infra/k8s/components/api-gateway
# refers to by name (staging-api, staging-edge). Mirrors envs/prod.

variable "api_domain" {
  description = "The staging API hostname; its DNS A record must point at `terraform output api_ip`."
  type        = string
}

module "cloud_armor" {
  source = "../../modules/cloud-armor"

  project_id = var.project_id
  name       = "${local.environment}-edge"
  preview    = true # staging logs WAF matches instead of blocking, to tune rules before prod enforces them
}

resource "google_compute_global_address" "api" {
  project = var.project_id
  name    = "${local.environment}-api"
}

resource "google_compute_managed_ssl_certificate" "api" {
  project = var.project_id
  name    = "${local.environment}-api"

  managed {
    domains = [var.api_domain]
  }
}

output "api_ip" {
  value = google_compute_global_address.api.address
}
