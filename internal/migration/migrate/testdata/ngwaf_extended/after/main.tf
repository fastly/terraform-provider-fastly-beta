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

resource "fastly_ngwaf_signal" "bots" {
  name        = "bots"
  description = "Known bad bots"
}

resource "fastly_ngwaf_workspace_redaction" "token" {
  workspace_id = var.workspace_id
  field        = "token"
  type         = "request_parameter"
}

resource "fastly_ngwaf_workspace_threshold" "logins" {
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

resource "fastly_ngwaf_workspace_alert_datadog_integration" "ops" {
  workspace_id = var.workspace_id
  description  = "Datadog"
  site         = "us1"
  authentication = {
    key          = var.alert_key
  }
}

resource "fastly_ngwaf_workspace_alert_mailing_list_integration" "security" {
  workspace_id = var.workspace_id
  description  = "Security team"
  address      = "security@example.com"
}

resource "fastly_ngwaf_workspace_alert_microsoft_teams_integration" "ops" {
  workspace_id = var.workspace_id
  authentication = {
    webhook      = var.alert_webhook
  }
}

resource "fastly_ngwaf_workspace_alert_opsgenie_integration" "ops" {
  workspace_id = var.workspace_id
  authentication = {
    key          = var.alert_key
  }
}

resource "fastly_ngwaf_workspace_alert_pagerduty_integration" "ops" {
  workspace_id = var.workspace_id
  authentication = {
    key          = var.alert_key
  }
}

resource "fastly_ngwaf_workspace_alert_webhook_integration" "ops" {
  workspace_id = var.workspace_id
  description  = "Webhook"
  authentication = {
    webhook      = var.alert_webhook
  }
}

resource "fastly_ngwaf_string_list" "paths" {
  name    = "paths"
  entries = ["/admin"]
}

resource "fastly_ngwaf_country_list" "countries" {
  name    = "countries"
  entries = ["AQ"]
}

resource "fastly_ngwaf_wildcard_list" "hosts" {
  name    = "hosts"
  entries = ["*.example.com"]
}

resource "fastly_ngwaf_signal_list" "signals" {
  name    = "signals"
  entries = ["SQLI"]
}

resource "fastly_ngwaf_workspace_ip_list" "office" {
  workspace_id = var.workspace_id
  name         = "office"
  entries      = ["192.0.2.0/24"]
}

resource "fastly_ngwaf_workspace_country_list" "countries" {
  workspace_id = var.workspace_id
  name         = "countries"
  entries      = ["AQ"]
}

resource "fastly_ngwaf_workspace_wildcard_list" "hosts" {
  workspace_id = var.workspace_id
  name         = "hosts"
  entries      = ["*.example.com"]
}

resource "fastly_ngwaf_workspace_signal_list" "signals" {
  workspace_id = var.workspace_id
  name         = "signals"
  entries      = ["XSS"]
}

resource "fastly_ngwaf_request_rule" "block_ip" {
  applies_to      = ["*"]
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

resource "fastly_ngwaf_signal_rule" "exclude_sqli" {
  applies_to     = [var.workspace_id]
  description    = "Exclude a false positive"
  enabled        = true
  group_operator = "all"

  action {
    signal = "SQLI"
  }

  condition {
    field    = "path"
    operator = "equals"
    value    = "/search"
  }
}

resource "fastly_ngwaf_workspace_request_rule" "allow_health" {
  workspace_id    = var.workspace_id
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
