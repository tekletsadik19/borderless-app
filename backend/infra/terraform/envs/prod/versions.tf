terraform {
  required_version = ">= 1.6"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
    # Only for google_project_service_identity (creating the Cloud SQL,
    # Secret Manager and Artifact Registry service agents before their
    # first resource, so they can be granted the CMEK keys first).
    google-beta = {
      source  = "hashicorp/google-beta"
      version = "~> 6.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }

  # State holds the generated database passwords. Keep it in a private,
  # versioned, CMEK-encrypted GCS bucket in the EU, in a separate admin
  # project; pass the bucket at init time:
  #   terraform init -backend-config="bucket=<prod state bucket>"
  backend "gcs" {
    prefix = "borderless/prod"
  }
}

provider "google" {
  project = var.project_id
  region  = var.region

  default_labels = local.labels
}

provider "google-beta" {
  project = var.project_id
  region  = var.region

  default_labels = local.labels
}
