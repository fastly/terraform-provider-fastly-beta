# data.fastly_compute_acls.all is only mentioned here.
output "acl_names" {
  value = [for acl in data.fastly_acls.all.acls : acl.name]
}

output "account_signal_tags" {
  value = [for signal in data.fastly_ngwaf_signals.account.signals : signal.reference_id]
}

output "workspace_signal_tags" {
  value = data.fastly_ngwaf_workspace_signals.workspace.signals[*].reference_id
}

output "slack_alert_ids" {
  value = [for alert in data.fastly_ngwaf_workspace_alert_slack_integrations.slack.alerts : alert.id]
}

output "pop_codes" {
  value = sort([for pop in data.fastly_datacenters.all.pops : pop.code])
}

output "pop_count" {
  value = length(data.fastly_datacenters.all.pops)
}
