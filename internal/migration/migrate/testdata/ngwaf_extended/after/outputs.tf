output "signal_reference" {
  value = fastly_ngwaf_signal.bots.reference_id
}

output "redaction_id" {
  value = fastly_ngwaf_workspace_redaction.token.id
}

output "threshold_id" {
  value = fastly_ngwaf_workspace_threshold.logins.id
}

output "alert_ids" {
  value = [
    fastly_ngwaf_workspace_alert_datadog_integration.ops.id,
    fastly_ngwaf_workspace_alert_mailing_list_integration.security.id,
    fastly_ngwaf_workspace_alert_microsoft_teams_integration.ops.id,
    fastly_ngwaf_workspace_alert_opsgenie_integration.ops.id,
    fastly_ngwaf_workspace_alert_pagerduty_integration.ops.id,
    fastly_ngwaf_workspace_alert_webhook_integration.ops.id,
  ]
}

output "mailing_list_address" {
  value = fastly_ngwaf_workspace_alert_mailing_list_integration.security.address
}

output "list_ids" {
  value = {
    paths       = fastly_ngwaf_string_list.paths.id
    countries   = fastly_ngwaf_country_list.countries.id
    hosts       = fastly_ngwaf_wildcard_list.hosts.id
    signals     = fastly_ngwaf_signal_list.signals.id
    office      = fastly_ngwaf_workspace_ip_list.office.id
    ws_country  = fastly_ngwaf_workspace_country_list.countries.id
    ws_hosts    = fastly_ngwaf_workspace_wildcard_list.hosts.id
    ws_signals  = fastly_ngwaf_workspace_signal_list.signals.id
  }
}

output "rule_ids" {
  value = [
    fastly_ngwaf_request_rule.block_ip.id,
    fastly_ngwaf_signal_rule.exclude_sqli.id,
    fastly_ngwaf_workspace_request_rule.allow_health.id,
  ]
}
