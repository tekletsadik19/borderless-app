module "network" {
  source = "../../modules/network"

  project_id = module.project.project_id
  name       = local.environment
  region     = var.region
}

module "gke" {
  source = "../../modules/gke"

  project_id = module.project.project_id
  name       = "borderless-${local.environment}"
  region     = var.region

  network             = module.network.network_self_link
  subnetwork          = module.network.subnet_self_link
  pods_range_name     = module.network.pods_range_name
  services_range_name = module.network.services_range_name

  master_authorized_networks = var.master_authorized_networks

  database_encryption_key = module.kms_primary.key_ids["gke-secrets"]
  boot_disk_kms_key       = module.kms_primary.key_ids["gke-disks"]

  labels = local.labels

  # The keys must be usable by the GKE and Compute agents before the
  # cluster is created, or creation fails.
  depends_on = [module.kms_primary]
}
