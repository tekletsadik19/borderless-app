# The environment's VPC: one private subnet for the GKE cluster (with
# secondary ranges for pods and services), Private Service Access for
# Cloud SQL, and Cloud NAT for the egress the services genuinely need
# (Temporal Cloud, partner APIs). Nothing in it has an external IP.

variable "project_id" {
  type = string
}

variable "name" {
  type = string
}

variable "region" {
  type = string

  validation {
    condition     = startswith(var.region, "europe-")
    error_message = "Borderless data stays in the EU: region must be a europe-* region."
  }
}

variable "subnet_cidr" {
  description = "Primary range of the cluster subnet (nodes and internal load balancers)."
  type        = string
  default     = "10.10.0.0/20"
}

variable "pods_cidr" {
  type    = string
  default = "10.16.0.0/14"
}

variable "services_cidr" {
  type    = string
  default = "10.20.0.0/20"
}

variable "psa_prefix_length" {
  description = "Size of the range reserved for Private Service Access (Cloud SQL private IPs)."
  type        = number
  default     = 20
}

variable "nat_log_filter" {
  type    = string
  default = "ERRORS_ONLY"
}

resource "google_compute_network" "this" {
  project                         = var.project_id
  name                            = var.name
  auto_create_subnetworks         = false
  routing_mode                    = "REGIONAL"
  delete_default_routes_on_create = false
}

resource "google_compute_subnetwork" "gke" {
  project                  = var.project_id
  name                     = "${var.name}-gke"
  region                   = var.region
  network                  = google_compute_network.this.id
  ip_cidr_range            = var.subnet_cidr
  private_ip_google_access = true # Google APIs without public IPs

  secondary_ip_range {
    range_name    = "pods"
    ip_cidr_range = var.pods_cidr
  }

  secondary_ip_range {
    range_name    = "services"
    ip_cidr_range = var.services_cidr
  }

  # Flow logs: evidence for incident investigation (DORA).
  log_config {
    aggregation_interval = "INTERVAL_5_SEC"
    flow_sampling        = 0.5
    metadata             = "INCLUDE_ALL_METADATA"
  }
}

# Private Service Access: Cloud SQL instances get their private IPs from
# this range, peered into the VPC. They have no public IP at all.
resource "google_compute_global_address" "psa" {
  project       = var.project_id
  name          = "${var.name}-psa"
  purpose       = "VPC_PEERING"
  address_type  = "INTERNAL"
  prefix_length = var.psa_prefix_length
  network       = google_compute_network.this.id
}

resource "google_service_networking_connection" "psa" {
  network                 = google_compute_network.this.id
  service                 = "servicenetworking.googleapis.com"
  reserved_peering_ranges = [google_compute_global_address.psa.name]
  deletion_policy         = "ABANDON"
}

# Egress for private nodes (no external IPs anywhere): Temporal Cloud,
# partner APIs, Apple's JWKS.
resource "google_compute_router" "this" {
  project = var.project_id
  name    = "${var.name}-router"
  region  = var.region
  network = google_compute_network.this.id
}

resource "google_compute_router_nat" "this" {
  project                            = var.project_id
  name                               = "${var.name}-nat"
  router                             = google_compute_router.this.name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"

  log_config {
    enable = true
    filter = var.nat_log_filter
  }
}

# GCP denies ingress by default; these make the intent explicit and
# visible, and log anything that hits them.
resource "google_compute_firewall" "deny_all_ingress" {
  project   = var.project_id
  name      = "${var.name}-deny-all-ingress"
  network   = google_compute_network.this.id
  direction = "INGRESS"
  priority  = 65534

  deny {
    protocol = "all"
  }

  source_ranges = ["0.0.0.0/0"]

  log_config {
    metadata = "INCLUDE_ALL_METADATA"
  }
}

# Google front ends and health checkers, for the future api-gateway load
# balancer.
resource "google_compute_firewall" "allow_google_health_checks" {
  project   = var.project_id
  name      = "${var.name}-allow-health-checks"
  network   = google_compute_network.this.id
  direction = "INGRESS"
  priority  = 1000

  allow {
    protocol = "tcp"
  }

  source_ranges = ["35.191.0.0/16", "130.211.0.0/22"]
}

output "network_id" {
  value = google_compute_network.this.id
}

output "network_self_link" {
  value = google_compute_network.this.self_link
}

output "network_name" {
  value = google_compute_network.this.name
}

output "subnet_self_link" {
  value = google_compute_subnetwork.gke.self_link
}

output "pods_range_name" {
  value = "pods"
}

output "services_range_name" {
  value = "services"
}

output "psa_range_name" {
  description = "Allocated range name for Cloud SQL. Available only once the peering exists."
  value       = google_compute_global_address.psa.name
  depends_on  = [google_service_networking_connection.psa]
}
