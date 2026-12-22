terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

moved {
  from = fastly_ngwaf_account_list.countries
  to   = fastly_ngwaf_country_list.countries
}

moved {
  from = fastly_ngwaf_account_list.hosts
  to   = fastly_ngwaf_wildcard_list.hosts
}

moved {
  from = fastly_ngwaf_account_list.paths
  to   = fastly_ngwaf_string_list.paths
}

moved {
  from = fastly_ngwaf_account_list.signals
  to   = fastly_ngwaf_signal_list.signals
}

moved {
  from = fastly_ngwaf_account_rule.block_ip
  to   = fastly_ngwaf_request_rule.block_ip
}

moved {
  from = fastly_ngwaf_account_rule.exclude_sqli
  to   = fastly_ngwaf_signal_rule.exclude_sqli
}

moved {
  from = fastly_ngwaf_account_signal.bots
  to   = fastly_ngwaf_signal.bots
}

moved {
  from = fastly_ngwaf_alert_datadog_integration.ops
  to   = fastly_ngwaf_workspace_alert_datadog_integration.ops
}

moved {
  from = fastly_ngwaf_alert_mailing_list_integration.security
  to   = fastly_ngwaf_workspace_alert_mailing_list_integration.security
}

moved {
  from = fastly_ngwaf_alert_microsoft_teams_integration.ops
  to   = fastly_ngwaf_workspace_alert_microsoft_teams_integration.ops
}

moved {
  from = fastly_ngwaf_alert_opsgenie_integration.ops
  to   = fastly_ngwaf_workspace_alert_opsgenie_integration.ops
}

moved {
  from = fastly_ngwaf_alert_pagerduty_integration.ops
  to   = fastly_ngwaf_workspace_alert_pagerduty_integration.ops
}

moved {
  from = fastly_ngwaf_alert_webhook_integration.ops
  to   = fastly_ngwaf_workspace_alert_webhook_integration.ops
}

moved {
  from = fastly_ngwaf_redaction.token
  to   = fastly_ngwaf_workspace_redaction.token
}

moved {
  from = fastly_ngwaf_thresholds.logins
  to   = fastly_ngwaf_workspace_threshold.logins
}

moved {
  from = fastly_ngwaf_workspace_list.countries
  to   = fastly_ngwaf_workspace_country_list.countries
}

moved {
  from = fastly_ngwaf_workspace_list.hosts
  to   = fastly_ngwaf_workspace_wildcard_list.hosts
}

moved {
  from = fastly_ngwaf_workspace_list.office
  to   = fastly_ngwaf_workspace_ip_list.office
}

moved {
  from = fastly_ngwaf_workspace_list.signals
  to   = fastly_ngwaf_workspace_signal_list.signals
}

moved {
  from = fastly_ngwaf_workspace_rule.allow_health
  to   = fastly_ngwaf_workspace_request_rule.allow_health
}
