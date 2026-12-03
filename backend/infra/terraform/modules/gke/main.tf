# A private, regional GKE Standard cluster.
#
#   - Private nodes (no external IPs) and a private control-plane
#     endpoint reachable only from the authorised networks.
#   - Workload Identity: pods get Google credentials through their
#     Kubernetes service account; no service account keys exist.
#   - Dataplane V2 (eBPF), which enforces Kubernetes NetworkPolicy.
#   - Shielded nodes with secure boot, the hardened COS image, and boot
#     disks and Kubernetes Secrets (etcd) encrypted with our KMS keys.
#   - Binary Authorization evaluated against the project policy, so
#     only images it admits can run (the policy is in envs/prod/security.tf).
#   - REGULAR release channel: Google patches the control plane and
#     nodes inside the maintenance window.

variable "project_id" {
  type = string
}

variable "name" {
  type = string
}

variable "region" {
  description = "A regional cluster: control plane and nodes spread across the region's zones."
  type        = string

  validation {
    condition     = startswith(var.region, "europe-")
    error_message = "Borderless data stays in the EU: region must be a europe-* region."
  }
}

variable "network" {
  type = string
}

variable "subnetwork" {
  type = string
}

variable "pods_range_name" {
  type = string
}

variable "services_range_name" {
  type = string
}

variable "master_ipv4_cidr_block" {
  description = "A /28 for the control plane's private endpoint; must not overlap any other range."
  type        = string
  default     = "172.16.0.0/28"
}

variable "master_authorized_networks" {
  description = "Internal CIDRs allowed to reach the private control-plane endpoint (a bastion or VPN range), name -> CIDR. Public ranges are refused because the endpoint is private."
  type        = map(string)

  validation {
    condition = alltrue([
      for cidr in values(var.master_authorized_networks) :
      can(regex("^(10\\.|172\\.(1[6-9]|2[0-9]|3[01])\\.|192\\.168\\.)", cidr))
    ])
    error_message = "The control-plane endpoint is private: authorised networks must be RFC 1918 ranges."
  }
}

variable "database_encryption_key" {
  description = "KMS key (same region) that encrypts Kubernetes Secrets in etcd."
  type        = string
}

variable "boot_disk_kms_key" {
  description = "KMS key (same region) that encrypts node boot disks."
  type        = string
}

variable "binauthz_evaluation_mode" {
  description = "PROJECT_SINGLETON_POLICY_ENFORCE evaluates every pod against the project's Binary Authorization policy (whose enforcement mode decides whether it blocks or only logs)."
  type        = string
  default     = "PROJECT_SINGLETON_POLICY_ENFORCE"
}

variable "node_machine_type" {
  type    = string
  default = "e2-standard-4"
}

variable "node_min_per_zone" {
  type    = number
  default = 1
}

variable "node_max_per_zone" {
  type    = number
  default = 3
}

variable "maintenance_start_time" {
  description = "Daily maintenance window start, HH:MM in UTC."
  type        = string
  default     = "01:00"
}

variable "labels" {
  type    = map(string)
  default = {}
}

# Nodes run as a dedicated service account with only what nodes need:
# write logs and metrics, pull images. Never the Compute default SA,
# which has Editor on the project.
resource "google_service_account" "nodes" {
  project      = var.project_id
  account_id   = "${var.name}-nodes"
  display_name = "GKE nodes for ${var.name}"
}

resource "google_project_iam_member" "nodes" {
  for_each = toset([
    "roles/logging.logWriter",
    "roles/monitoring.metricWriter",
    "roles/monitoring.viewer",
    "roles/stackdriver.resourceMetadata.writer",
    "roles/autoscaling.metricsWriter",
    "roles/artifactregistry.reader",
  ])

  project = var.project_id
  role    = each.key
  member  = "serviceAccount:${google_service_account.nodes.email}"
}

resource "google_container_cluster" "this" {
  project  = var.project_id
  name     = var.name
  location = var.region

  network    = var.network
  subnetwork = var.subnetwork

  deletion_protection = true

  # The default pool cannot be configured the way we need; replace it.
  remove_default_node_pool = true
  initial_node_count       = 1

  release_channel {
    channel = "REGULAR"
  }

  networking_mode   = "VPC_NATIVE"
  datapath_provider = "ADVANCED_DATAPATH" # Dataplane V2: NetworkPolicy enforced by eBPF

  ip_allocation_policy {
    cluster_secondary_range_name  = var.pods_range_name
    services_secondary_range_name = var.services_range_name
  }

  private_cluster_config {
    enable_private_nodes    = true
    enable_private_endpoint = true
    master_ipv4_cidr_block  = var.master_ipv4_cidr_block

    master_global_access_config {
      enabled = false
    }
  }

  master_authorized_networks_config {
    gcp_public_cidrs_access_enabled = false

    dynamic "cidr_blocks" {
      for_each = var.master_authorized_networks
      content {
        display_name = cidr_blocks.key
        cidr_block   = cidr_blocks.value
      }
    }
  }

  workload_identity_config {
    workload_pool = "${var.project_id}.svc.id.goog"
  }

  enable_shielded_nodes = true
  enable_legacy_abac    = false

  master_auth {
    client_certificate_config {
      issue_client_certificate = false
    }
  }

  database_encryption {
    state    = "ENCRYPTED"
    key_name = var.database_encryption_key
  }

  binary_authorization {
    evaluation_mode = var.binauthz_evaluation_mode
  }

  security_posture_config {
    mode               = "BASIC"
    vulnerability_mode = "VULNERABILITY_BASIC"
  }

  # For the future api-gateway (Gateway API + Cloud Armor).
  gateway_api_config {
    channel = "CHANNEL_STANDARD"
  }

  logging_config {
    enable_components = ["SYSTEM_COMPONENTS", "WORKLOADS", "APISERVER"]
  }

  monitoring_config {
    enable_components = ["SYSTEM_COMPONENTS"]
    managed_prometheus {
      enabled = true
    }
  }

  maintenance_policy {
    daily_maintenance_window {
      start_time = var.maintenance_start_time
    }
  }

  resource_labels = var.labels

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_container_node_pool" "default" {
  project  = var.project_id
  name     = "default"
  location = var.region
  cluster  = google_container_cluster.this.name

  initial_node_count = var.node_min_per_zone

  autoscaling {
    min_node_count = var.node_min_per_zone
    max_node_count = var.node_max_per_zone
  }

  management {
    auto_repair  = true
    auto_upgrade = true
  }

  upgrade_settings {
    max_surge       = 1
    max_unavailable = 0
  }

  node_config {
    machine_type      = var.node_machine_type
    image_type        = "COS_CONTAINERD"
    disk_type         = "pd-balanced"
    disk_size_gb      = 100
    boot_disk_kms_key = var.boot_disk_kms_key

    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"] # access is governed by IAM, not scopes

    shielded_instance_config {
      enable_secure_boot          = true
      enable_integrity_monitoring = true
    }

    # Pods see the GKE metadata server (Workload Identity), never the
    # node's own credentials.
    workload_metadata_config {
      mode = "GKE_METADATA"
    }

    metadata = {
      disable-legacy-endpoints = "true"
    }

    resource_labels = var.labels
  }

  lifecycle {
    ignore_changes = [initial_node_count]
  }
}

output "name" {
  value = google_container_cluster.this.name
}

output "location" {
  value = google_container_cluster.this.location
}

output "workload_pool" {
  value = "${var.project_id}.svc.id.goog"
}

output "node_service_account" {
  value = google_service_account.nodes.email
}
