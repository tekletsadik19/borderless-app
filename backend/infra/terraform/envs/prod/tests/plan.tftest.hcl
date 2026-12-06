# Offline plan of the whole production configuration against mocked
# providers: evaluates every expression, for_each, precondition and
# variable validation without a GCP project or credentials. Runs in CI
# (.github/workflows/infra-ci.yml):
#   terraform init -backend=false && terraform test

mock_provider "google" {}
mock_provider "google-beta" {}
mock_provider "random" {}

variables {
  project_id      = "borderless-prod-test"
  folder_id       = "123456789012"
  billing_account = "000000-000000-000000"
  api_domain      = "api.example.eu"
  master_authorized_networks = {
    ops-vpn = "10.200.0.0/24"
  }
  vpc_sc_access_policy_id = "987654321"
}

run "plans" {
  command = plan

  assert {
    condition     = length(module.postgres) == 13
    error_message = "One database per service with Postgres."
  }

  assert {
    condition     = length(module.identity) == 14 && length(module.migrate_identity) == 13
    error_message = "A runtime identity per service and a migration identity per database."
  }

  assert {
    condition     = length(module.vpc_sc) == 1
    error_message = "The perimeter is created once an access policy is given."
  }
}

run "refuses_non_eu_region" {
  command = plan

  variables {
    region = "us-central1"
  }

  expect_failures = [var.region]
}

run "refuses_public_authorized_network" {
  command = plan

  variables {
    master_authorized_networks = { anywhere = "0.0.0.0/0" }
  }

  expect_failures = [var.master_authorized_networks]
}
