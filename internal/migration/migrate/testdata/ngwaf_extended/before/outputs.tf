output "signal_reference" {
  value = fastly_ngwaf_account_signal.bots.reference_id
}

output "redaction_id" {
  value = fastly_ngwaf_redaction.token.id
}

output "threshold_id" {
  value = fastly_ngwaf_thresholds.logins.id
}

output "alert_ids" {
  value = [
    fastly_ngwaf_alert_datadog_integration.ops.id,
    fastly_ngwaf_alert_mailing_list_integration.security.id,
    fastly_ngwaf_alert_microsoft_teams_integration.ops.id,
    fastly_ngwaf_alert_opsgenie_integration.ops.id,
    fastly_ngwaf_alert_pagerduty_integration.ops.id,
    fastly_ngwaf_alert_webhook_integration.ops.id,
  ]
}

output "mailing_list_address" {
  value = fastly_ngwaf_alert_mailing_list_integration.security.address
}

output "list_ids" {
  value = {
    paths       = fastly_ngwaf_account_list.paths.id
    countries   = fastly_ngwaf_account_list.countries.id
    hosts       = fastly_ngwaf_account_list.hosts.id
    signals     = fastly_ngwaf_account_list.signals.id
    office      = fastly_ngwaf_workspace_list.office.id
    ws_country  = fastly_ngwaf_workspace_list.countries.id
    ws_hosts    = fastly_ngwaf_workspace_list.hosts.id
    ws_signals  = fastly_ngwaf_workspace_list.signals.id
  }
}

output "rule_ids" {
  value = [
    fastly_ngwaf_account_rule.block_ip.id,
    fastly_ngwaf_account_rule.exclude_sqli.id,
    fastly_ngwaf_workspace_rule.allow_health.id,
  ]
}
