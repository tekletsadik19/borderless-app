terraform {
  required_version = ">= 1.6"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }

  # State holds the generated database passwords. Keep it in a private,
  # versioned GCS bucket; pass the bucket at init time:
  #   terraform init -backend-config="bucket=<state bucket>"
  backend "gcs" {
    prefix = "borderless/staging"
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
}
