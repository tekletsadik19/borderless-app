# Cloud Armor policy for the public edge (the future api-gateway's
# external HTTPS load balancer, attached through a GCPBackendPolicy or
# BackendConfig once the gateway exists).
#
# Rule order (lower number first):
#   1000-1999  OWASP Top 10 preconfigured WAF rules (ModSecurity CRS 3.3)
#   2000       per-client rate limit, then a temporary ban
#   2147483647 default: allow
#
# Every rule starts in preview (log, don't block) when `preview` is
# true, which is how a WAF is rolled out without blocking legitimate
# customers on day one: read the logs, tune exclusions, then enforce.

variable "project_id" {
  type = string
}

variable "name" {
  type = string
}

variable "preview" {
  description = "Log matches instead of blocking them. Turn off once the logs show no false positives."
  type        = bool
  default     = false
}

variable "waf_sensitivity" {
  description = "ModSecurity paranoia level 1-4: higher catches more, with more false positives."
  type        = number
  default     = 1
}

variable "rate_limit_requests" {
  description = "Requests allowed per client IP per interval before throttling."
  type        = number
  default     = 300
}

variable "rate_limit_interval_sec" {
  type    = number
  default = 60
}

variable "ban_duration_sec" {
  description = "How long a client that keeps exceeding the limit is banned."
  type        = number
  default     = 600
}

locals {
  # Preconfigured expression sets, one rule each so each can be tuned or
  # previewed on its own.
  waf_rules = {
    1000 = "sqli-v33-stable"
    1001 = "xss-v33-stable"
    1002 = "lfi-v33-stable"
    1003 = "rfi-v33-stable"
    1004 = "rce-v33-stable"
    1005 = "methodenforcement-v33-stable"
    1006 = "scannerdetection-v33-stable"
    1007 = "protocolattack-v33-stable"
    1008 = "sessionfixation-v33-stable"
    1009 = "cve-canary"
  }
}

resource "google_compute_security_policy" "this" {
  project     = var.project_id
  name        = var.name
  description = "Edge policy for the Borderless API: OWASP CRS + per-IP rate limiting."
  type        = "CLOUD_ARMOR"

  advanced_options_config {
    json_parsing = "STANDARD" # inspect JSON bodies field by field (gRPC-Web/Connect JSON)
    log_level    = "VERBOSE"
  }

  adaptive_protection_config {
    layer_7_ddos_defense_config {
      enable = true
    }
  }

  dynamic "rule" {
    for_each = local.waf_rules
    content {
      action   = "deny(403)"
      priority = rule.key
      preview  = var.preview

      match {
        expr {
          expression = "evaluatePreconfiguredWaf('${rule.value}', {'sensitivity': ${var.waf_sensitivity}})"
        }
      }

      description = "OWASP: ${rule.value}"
    }
  }

  rule {
    action      = "rate_based_ban"
    priority    = 2000
    preview     = var.preview
    description = "Per-IP rate limit, then a temporary ban."

    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = ["*"]
      }
    }

    rate_limit_options {
      conform_action   = "allow"
      exceed_action    = "deny(429)"
      enforce_on_key   = "IP"
      ban_duration_sec = var.ban_duration_sec

      rate_limit_threshold {
        count        = var.rate_limit_requests
        interval_sec = var.rate_limit_interval_sec
      }

      ban_threshold {
        count        = var.rate_limit_requests * 3
        interval_sec = var.rate_limit_interval_sec * 5
      }
    }
  }

  rule {
    action      = "allow"
    priority    = 2147483647
    description = "Default: allow what no rule above refused."

    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = ["*"]
      }
    }
  }
}

output "id" {
  value = google_compute_security_policy.this.id
}

output "name" {
  value = google_compute_security_policy.this.name
}
