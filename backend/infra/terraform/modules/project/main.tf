# A GCP project for one Borderless environment, under a folder, on a
# billing account, with only the APIs the environment uses.
#
# No default network (auto_create_network = false): the default VPC
# comes with permissive firewall rules and a subnet in every region of
# the world, which is the opposite of EU-only.

variable "project_id" {
  description = "Globally unique project id, e.g. borderless-prod-eu."
  type        = string
}

variable "name" {
  type = string
}

variable "folder_id" {
  description = "Numeric folder id the project is created in (folders/<id> without the prefix)."
  type        = string
}

variable "billing_account" {
  description = "Billing account id, XXXXXX-XXXXXX-XXXXXX."
  type        = string
}

variable "labels" {
  type    = map(string)
  default = {}
}

variable "apis" {
  description = "APIs to enable."
  type        = set(string)
}

resource "google_project" "this" {
  project_id          = var.project_id
  name                = var.name
  folder_id           = var.folder_id
  billing_account     = var.billing_account
  labels              = var.labels
  auto_create_network = false

  # A production project is never deleted by Terraform; shutting it down
  # is a deliberate, out-of-band decision.
  deletion_policy = "PREVENT"

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_project_service" "this" {
  for_each = var.apis

  project = google_project.this.project_id
  service = each.key

  disable_on_destroy         = false
  disable_dependent_services = false
}

output "project_id" {
  description = "The project id, available only once the project and its APIs exist (so anything using it waits for them)."
  value       = google_project.this.project_id
  depends_on  = [google_project_service.this]
}

output "number" {
  value = google_project.this.number
}
