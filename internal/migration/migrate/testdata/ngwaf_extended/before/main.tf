variable "workspace_id" {
  type    = string
  default = "ws-123"
}

variable "alert_key" {
  type      = string
  sensitive = true
}

variable "alert_webhook" {
  type      = string
  sensitive = true
}

resource "fastly_ngwaf_account_signal" "bots" {
  applies_to  = ["*"]
  name        = "bots"
  description = "Known bad bots"
}

resource "fastly_ngwaf_redaction" "token" {
  workspace_id = var.workspace_id
  field        = "token"
  type         = "request_parameter"
}

resource "fastly_ngwaf_thresholds" "logins" {
  workspace_id = var.workspace_id
  name         = "login-burst"
  signal       = "LOGINATTEMPT"
  action       = "block"
  interval     = 60
  limit        = 25
  duration     = 300
  enabled      = true
  dont_notify  = false
}

resource "fastly_ngwaf_alert_datadog_integration" "ops" {
  workspace_id = var.workspace_id
  description  = "Datadog"
  site         = "us1"
  key          = var.alert_key
}

resource "fastly_ngwaf_alert_mailing_list_integration" "security" {
  workspace_id = var.workspace_id
  description  = "Security team"
  address      = "security@example.com"
}

resource "fastly_ngwaf_alert_microsoft_teams_integration" "ops" {
  workspace_id = var.workspace_id
  webhook      = var.alert_webhook
}

resource "fastly_ngwaf_alert_opsgenie_integration" "ops" {
  workspace_id = var.workspace_id
  key          = var.alert_key
}

resource "fastly_ngwaf_alert_pagerduty_integration" "ops" {
  workspace_id = var.workspace_id
  key          = var.alert_key
}

resource "fastly_ngwaf_alert_webhook_integration" "ops" {
  workspace_id = var.workspace_id
  description  = "Webhook"
  webhook      = var.alert_webhook
}

resource "fastly_ngwaf_account_list" "paths" {
  name    = "paths"
  type    = "string"
  entries = ["/admin"]
}

resource "fastly_ngwaf_account_list" "countries" {
  name    = "countries"
  type    = "country"
  entries = ["AQ"]
}

resource "fastly_ngwaf_account_list" "hosts" {
  name    = "hosts"
  type    = "wildcard"
  entries = ["*.example.com"]
}

resource "fastly_ngwaf_account_list" "signals" {
  name    = "signals"
  type    = "signal"
  entries = ["SQLI"]
}

resource "fastly_ngwaf_workspace_list" "office" {
  workspace_id = var.workspace_id
  name         = "office"
  type         = "ip"
  entries      = ["192.0.2.0/24"]
}

resource "fastly_ngwaf_workspace_list" "countries" {
  workspace_id = var.workspace_id
  name         = "countries"
  type         = "country"
  entries      = ["AQ"]
}

resource "fastly_ngwaf_workspace_list" "hosts" {
  workspace_id = var.workspace_id
  name         = "hosts"
  type         = "wildcard"
  entries      = ["*.example.com"]
}

resource "fastly_ngwaf_workspace_list" "signals" {
  workspace_id = var.workspace_id
  name         = "signals"
  type         = "signal"
  entries      = ["XSS"]
}

resource "fastly_ngwaf_account_rule" "block_ip" {
  applies_to      = ["*"]
  type            = "request"
  description     = "Block an address"
  enabled         = true
  request_logging = "sampled"
  group_operator  = "all"

  action {
    type = "block"
  }

  condition {
    field    = "ip"
    operator = "equals"
    value    = "192.0.2.1"
  }

  group_condition {
    group_operator = "all"

    condition {
      field    = "method"
      operator = "equals"
      value    = "POST"
    }
  }
}

resource "fastly_ngwaf_account_rule" "exclude_sqli" {
  applies_to     = [var.workspace_id]
  type           = "signal"
  description    = "Exclude a false positive"
  enabled        = true
  group_operator = "all"

  action {
    type   = "exclude_signal"
    signal = "SQLI"
  }

  condition {
    field    = "path"
    operator = "equals"
    value    = "/search"
  }
}

resource "fastly_ngwaf_workspace_rule" "allow_health" {
  workspace_id    = var.workspace_id
  type            = "request"
  description     = "Allow health checks"
  enabled         = true
  request_logging = "none"
  group_operator  = "any"

  action {
    type = "allow"
  }

  condition {
    field    = "path"
    operator = "equals"
    value    = "/healthz"
  }
}
