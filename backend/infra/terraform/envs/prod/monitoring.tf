# Alerts the disaster-recovery runbook relies on.
#
# The services log JSON through log/slog (backend/libs/observability),
# so a line's message is jsonPayload.msg in Cloud Logging.

# The ledger's continuous invariant checks (backend/services/ledger,
# "Invariant checks"). Any violation pages: after a restore, a clean
# run of these checks is the go/no-go for reopening traffic.
resource "google_logging_metric" "ledger_invariant_violations" {
  project     = module.project.project_id
  name        = "ledger_invariant_violations"
  description = "Ledger invariant check failures, labelled by check."
  filter      = <<-EOT
    resource.type="k8s_container"
    resource.labels.namespace_name="borderless"
    labels.k8s-pod/app="ledger"
    jsonPayload.msg="ledger invariant violated"
  EOT

  metric_descriptor {
    metric_kind = "DELTA"
    value_type  = "INT64"

    labels {
      key        = "check"
      value_type = "STRING"
    }
  }

  label_extractors = {
    check = "EXTRACT(jsonPayload.check)"
  }
}

resource "google_monitoring_alert_policy" "ledger_invariant" {
  project      = module.project.project_id
  display_name = "Ledger invariant violated"
  combiner     = "OR"
  severity     = "CRITICAL"

  conditions {
    display_name = "any violation"

    condition_threshold {
      filter          = "resource.type = \"k8s_container\" AND metric.type = \"logging.googleapis.com/user/${google_logging_metric.ledger_invariant_violations.name}\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"

      aggregations {
        alignment_period   = "300s"
        per_series_aligner = "ALIGN_SUM"
      }
    }
  }

  documentation {
    content   = "The ledger's books do not balance. Stop payouts and follow backend/services/ledger/README.md \"Invariant checks\" and docs/runbooks/disaster-recovery.md."
    mime_type = "text/markdown"
  }

  notification_channels = var.alert_notification_channels
}

# The daily export failed (or did not run): the DR-region copy is
# getting older than the runbook promises.
resource "google_monitoring_alert_policy" "sql_export_failed" {
  project      = module.project.project_id
  display_name = "Daily database export failed"
  combiner     = "OR"
  severity     = "ERROR"

  conditions {
    display_name = "workflow execution failed"

    condition_threshold {
      filter          = "resource.type = \"workflows.googleapis.com/Workflow\" AND resource.labels.workflow_id = \"${google_workflows_workflow.sql_export.name}\" AND metric.type = \"workflows.googleapis.com/finished_execution_count\" AND metric.labels.status = \"FAILED\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"

      aggregations {
        alignment_period   = "3600s"
        per_series_aligner = "ALIGN_SUM"
      }
    }
  }

  documentation {
    content   = "Re-run the prod-sql-export workflow; see docs/runbooks/disaster-recovery.md \"Backup layers\"."
    mime_type = "text/markdown"
  }

  notification_channels = var.alert_notification_channels
}
