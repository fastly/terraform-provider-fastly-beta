# Data source migration classification

`fastly-tf-migrate` classifies every Fastly data source that existing configurations can declare. The
table is generated from the compatibility registry (`internal/migration/compatibility/datasources.go`)
and checked against the target provider's schemas by `TestDataSourceMappingsMatchTargetProviderSchemas`,
so a mapping can't be enabled unless the target data source and every mapped attribute exist.

## Classes

- **Compatible**: the name and result shape are unchanged, or only gained fields. Configuration that
  reads the data source stays valid. The CLI blocks only the specific expressions called out in the
  notes.
- **Rewritable**: the data source is renamed, or result fields are renamed. The CLI rewrites the
  declaration and every reference together, across files and local modules, and preserves labels,
  provider aliases, comments and unrelated configuration.
- **Blocked**: there is no verified target. `analyze` and `migrate --dry-run` report the location,
  the reason and the remediation, and `migrate --write` leaves the project unchanged.

## Blocking rules that apply to renamed and compatible data sources

- A `data` block that sets an argument the target does not accept is blocked.
- A read of a result attribute that is not verified on a renamed data source is blocked.
- Order-changing lists: `fastly_datacenters` `pops` is a set in the target, so it has no stable order,
  and `fastly_ngwaf_account_signals`, `fastly_ngwaf_workspace_signals`, `fastly_ngwaf_account_rules`
  (`rules`) and `fastly_ngwaf_account_lists` (`lists`) return their list sorted by ID instead of in API
  order. Anything that depends on the order of these lists is blocked, whether the list is read directly,
  through a local that is exactly the attribute (or `tolist(...)` of it, with or without a `count` or
  `for_each` instance selector), or through `self` in a postcondition. Only these uses are accepted:
  - passing the list on unchanged, as a value or an argument;
  - `length`, `toset`, `contains`, `one` and `sort`;
  - a splat (`pops[*].code`) and `tolist`;
  - a `for` expression that does not use its key variable, or that builds an object.
  A splat, `tolist` or a list-valued `for` expression keeps the order, so whatever consumes its result is
  checked the same way. Anything else is blocked, including an index (`pops[0]`, `element`), `slice`,
  `reverse`, `chunklist`, `concat`, `join`, the key variable of a `for` expression or of a `dynamic` block
  (`rule.key`), and a loop result that is itself sliced or indexed. Select the element by a meaningful key
  instead, for example
  `one([for pop in data.fastly_datacenters.all.pops : pop if pop.code == "SJC"])`, or by `id` for signals.
- A read of the lookup `id` of a renamed data source (for example
  `triggers_replace = data.fastly_compute_acls.all.id`) is blocked, because the two providers return
  different lookup IDs for the same result and the dependent resource would be replaced. The `id` of an
  individual element inside the result, such as `acls[*].id`, migrates normally.
- `fastly_ai_runtime_control_virtual_keys`: the target no longer returns `model` for each key, so any
  read of it (`virtual_keys[*].model`, `k.model` in a `for` expression, `virtual_keys[0].model`) is
  blocked.
- A data source rename that would produce the same address as a data source the module already
  declares, in any of its files, is blocked. A declaration of the target type in another module does
  not collide.
- A module that declares a data source with a renamed type or renamed result fields moves to the
  target provider constraint (`>= 20.0.0`), even when it declares no resource that needs it.

## Known limits

- The computed `id` of a data source is a hash of its result and is not stable across providers.
  A direct read of it on a renamed data source is blocked; on other data sources, configuration that
  depends on its value needs a manual review.
- Fields renamed inside a result (`tag_name` to `reference_id`) are rewritten when they are read
  directly (`signals[*].tag_name`), through a `for` expression iterator, through the iterator of a
  `dynamic` block (`rule.value.tag_name`), through `self` inside the data block's own conditions, or
  through a local that is exactly the attribute (`[for s in local.signals : s.tag_name]`). A
  value that is first passed through a local, a variable or a module output and read later is not
  detected; `terraform validate` reports it as an unsupported attribute.

## Inventory

| Data source | Class | Target | Notes |
| --- | --- | --- | --- |
| `fastly_ai_runtime_control_provider_connections` | Compatible | same name | |
| `fastly_ai_runtime_control_providers` | Compatible | same name | |
| `fastly_ai_runtime_control_virtual_keys` | Compatible | same name | The model filter and the model field of each key are not available; a data block that sets model, or an expression that reads the model of a key, blocks the migration. |
| `fastly_api_security_discovered_operations` | Compatible | same name | operations becomes a list; nothing that worked on a set stops working. |
| `fastly_api_security_operation_tags` | Compatible | same name | tags becomes a list; nothing that worked on a set stops working. |
| `fastly_api_security_operations` | Compatible | same name | operations becomes a list; nothing that worked on a set stops working. |
| `fastly_audit_log_event_mapping` | Compatible | same name | |
| `fastly_bot_management_bots` | Compatible | same name | |
| `fastly_bot_management_categories` | Compatible | same name | |
| `fastly_bot_management_workspace` | Compatible | same name | |
| `fastly_compute_acls` | Rewritable | `fastly_acls` | Renamed; the result shape is identical. |
| `fastly_configstores` | Compatible | same name | |
| `fastly_datacenters` | Compatible | same name | pops becomes a set, so reading an element by position blocks the migration. Iteration, length and for expressions are unchanged. |
| `fastly_dictionaries` | Compatible | same name | |
| `fastly_dns_zones` | Compatible | same name | total is computed only; a data block that sets it blocks the migration. |
| `fastly_domains` | Compatible | same name | total is computed only; a data block that sets it blocks the migration. |
| `fastly_domains_v1` | Blocked | none | Replace it with fastly_domains by hand: the attributes and the computed id differ. |
| `fastly_ip_ranges` | Compatible | same name | |
| `fastly_kvstores` | Compatible | same name | |
| `fastly_ngwaf_account_lists` | Rewritable | `fastly_ngwaf_lists` | Renamed; the result shape is identical. |
| `fastly_ngwaf_account_rules` | Rewritable | `fastly_ngwaf_rules` | Renamed; each rule also reports applies_to. |
| `fastly_ngwaf_account_signals` | Rewritable | `fastly_ngwaf_signals` | Renamed; tag_name of each signal is read as reference_id. |
| `fastly_ngwaf_alert_datadog_integration` | Rewritable | `fastly_ngwaf_workspace_alert_datadog_integrations` | datadog_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_jira_integration` | Rewritable | `fastly_ngwaf_workspace_alert_jira_integrations` | jira_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_mailing_list_integration` | Rewritable | `fastly_ngwaf_workspace_alert_mailing_list_integrations` | mailing_list_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_microsoft_teams_integration` | Rewritable | `fastly_ngwaf_workspace_alert_microsoft_teams_integrations` | microsoft_teams_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_opsgenie_integration` | Rewritable | `fastly_ngwaf_workspace_alert_opsgenie_integrations` | opsgenie_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_pagerduty_integration` | Rewritable | `fastly_ngwaf_workspace_alert_pagerduty_integrations` | pagerduty_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_slack_integration` | Rewritable | `fastly_ngwaf_workspace_alert_slack_integrations` | slack_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_alert_webhook_integration` | Rewritable | `fastly_ngwaf_workspace_alert_webhook_integrations` | webhook_alerts is read as alerts, which gains a description field and becomes a list. |
| `fastly_ngwaf_redactions` | Rewritable | `fastly_ngwaf_workspace_redactions` | Renamed; redactions becomes a list. |
| `fastly_ngwaf_thresholds` | Rewritable | `fastly_ngwaf_workspace_thresholds` | Renamed; each threshold reports more fields. |
| `fastly_ngwaf_virtual_patches` | Rewritable | `fastly_ngwaf_workspace_virtual_patches` | Renamed; virtual_patches becomes a list and each patch reports a description. |
| `fastly_ngwaf_workspace_lists` | Compatible | same name | |
| `fastly_ngwaf_workspace_rules` | Compatible | same name | |
| `fastly_ngwaf_workspace_signals` | Rewritable | same name | tag_name of each signal is read as reference_id. |
| `fastly_ngwaf_workspaces` | Compatible | same name | |
| `fastly_package_hash` | Compatible | same name | |
| `fastly_secretstores` | Compatible | same name | |
| `fastly_services` | Compatible | same name | |
| `fastly_staging_ips` | Compatible | same name | |
| `fastly_tls_activation` | Compatible | same name | |
| `fastly_tls_activation_ids` | Compatible | same name | |
| `fastly_tls_certificate` | Compatible | same name | |
| `fastly_tls_certificate_ids` | Compatible | same name | |
| `fastly_tls_configuration` | Compatible | same name | Also reports staging_ip. |
| `fastly_tls_configuration_ids` | Compatible | same name | |
| `fastly_tls_domain` | Compatible | same name | |
| `fastly_tls_platform_certificate` | Compatible | same name | |
| `fastly_tls_platform_certificate_ids` | Compatible | same name | |
| `fastly_tls_private_key` | Compatible | same name | |
| `fastly_tls_private_key_ids` | Compatible | same name | |
| `fastly_tls_subscription` | Compatible | same name | |
| `fastly_tls_subscription_ids` | Compatible | same name | |
| `fastly_tsig_keys` | Compatible | same name | total is computed only; a data block that sets it blocks the migration. |
| `fastly_vcl_snippets` | Compatible | same name | Each snippet also reports dynamic. |
