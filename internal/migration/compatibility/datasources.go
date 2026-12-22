package compatibility

import "sort"

// DataSourceClass says what the migration can do with a legacy data source.
type DataSourceClass string

const (
	// DataSourceCompatible data sources keep their name and result shape, so
	// configuration that reads them is valid unchanged. Specific expressions
	// can still be blocked; see DataSourceMapping.
	DataSourceCompatible DataSourceClass = "compatible"
	// DataSourceRewritable data sources are renamed, or expose renamed
	// attributes, and the migration rewrites declarations and references.
	DataSourceRewritable DataSourceClass = "rewritable"
	// DataSourceBlocked data sources have no verified target and block migration.
	DataSourceBlocked DataSourceClass = "blocked"
)

// DataSourceMapping describes how a legacy data source maps to the target.
type DataSourceMapping struct {
	// To is the target data source type. It equals the legacy type when the
	// name is unchanged.
	To string
	// Attributes maps verified legacy result attributes to target attributes.
	// When nil, reads of any attribute are left alone. When set, a read of any
	// attribute not listed (other than id) blocks the rewrite.
	Attributes map[string]string
	// NestedAttributes maps a legacy result attribute to the renamed fields of
	// its elements, for example signals to {tag_name: reference_id}.
	NestedAttributes map[string]map[string]string
	// RemovedFields maps a result attribute to the fields of its elements that
	// the target no longer returns. Reading one blocks the migration.
	RemovedFields map[string][]string
	// Arguments lists the arguments a renamed data source still accepts.
	Arguments []string
	// RejectedArguments lists arguments that the target no longer accepts.
	RejectedArguments []string
}

// Rewrites reports whether the migration edits configuration for this mapping.
func (m DataSourceMapping) Rewrites(legacy string) bool {
	if m.To != legacy || len(m.NestedAttributes) != 0 {
		return true
	}
	for from, to := range m.Attributes {
		if from != to {
			return true
		}
	}
	return false
}

// DataSourceEntry is one row of the data source inventory.
type DataSourceEntry struct {
	Legacy  string
	Class   DataSourceClass
	Mapping DataSourceMapping
	Note    string
}

func same(legacy string) DataSourceMapping { return DataSourceMapping{To: legacy} }

func compatible(legacy, note string) DataSourceEntry {
	return DataSourceEntry{Legacy: legacy, Class: DataSourceCompatible, Mapping: same(legacy), Note: note}
}

func alertIntegration(suffix string) DataSourceEntry {
	legacy := "fastly_ngwaf_alert_" + suffix + "_integration"
	return DataSourceEntry{
		Legacy: legacy, Class: DataSourceRewritable,
		Mapping: DataSourceMapping{
			To:         "fastly_ngwaf_workspace_alert_" + suffix + "_integrations",
			Attributes: map[string]string{suffix + "_alerts": "alerts", "workspace_id": "workspace_id"},
			Arguments:  []string{"workspace_id"},
		},
		Note: suffix + "_alerts is read as alerts, which gains a description field and becomes a list.",
	}
}

func workspaceScoped(legacy, to, attribute, note string) DataSourceEntry {
	return DataSourceEntry{
		Legacy: legacy, Class: DataSourceRewritable,
		Mapping: DataSourceMapping{
			To:         to,
			Attributes: map[string]string{attribute: attribute, "workspace_id": "workspace_id"},
			Arguments:  []string{"workspace_id"},
		},
		Note: note,
	}
}

func accountScoped(legacy, to, attribute string, nested map[string]map[string]string, note string) DataSourceEntry {
	return DataSourceEntry{
		Legacy: legacy, Class: DataSourceRewritable,
		Mapping: DataSourceMapping{To: to, Attributes: map[string]string{attribute: attribute}, NestedAttributes: nested},
		Note:    note,
	}
}

var dataSourceTagName = map[string]map[string]string{"signals": {"tag_name": "reference_id"}}

var dataSourceEntries = []DataSourceEntry{
	compatible("fastly_ai_runtime_control_provider_connections", ""),
	compatible("fastly_ai_runtime_control_providers", ""),
	{
		Legacy: "fastly_ai_runtime_control_virtual_keys", Class: DataSourceCompatible,
		Mapping: DataSourceMapping{
			To:            "fastly_ai_runtime_control_virtual_keys",
			RemovedFields: map[string][]string{"virtual_keys": {"model"}},
		},
		Note: "The model filter and the model field of each key are not available; a data block that sets model, or an expression that reads the model of a key, blocks the migration.",
	},
	compatible("fastly_api_security_discovered_operations", "operations becomes a list; nothing that worked on a set stops working."),
	compatible("fastly_api_security_operation_tags", "tags becomes a list; nothing that worked on a set stops working."),
	compatible("fastly_api_security_operations", "operations becomes a list; nothing that worked on a set stops working."),
	compatible("fastly_audit_log_event_mapping", ""),
	compatible("fastly_bot_management_bots", ""),
	compatible("fastly_bot_management_categories", ""),
	compatible("fastly_bot_management_workspace", ""),
	compatible("fastly_configstores", ""),
	compatible("fastly_datacenters",
		"pops becomes a set, so reading an element by position blocks the migration. Iteration, length and for expressions are unchanged."),
	compatible("fastly_dictionaries", ""),
	{
		Legacy: "fastly_dns_zones", Class: DataSourceCompatible,
		Mapping: DataSourceMapping{To: "fastly_dns_zones", RejectedArguments: []string{"total"}},
		Note:    "total is computed only; a data block that sets it blocks the migration.",
	},
	{
		Legacy: "fastly_domains", Class: DataSourceCompatible,
		Mapping: DataSourceMapping{To: "fastly_domains", RejectedArguments: []string{"total"}},
		Note:    "total is computed only; a data block that sets it blocks the migration.",
	},
	{
		Legacy: "fastly_domains_v1", Class: DataSourceBlocked,
		Note: "Replace it with fastly_domains by hand: the attributes and the computed id differ.",
	},
	compatible("fastly_ip_ranges", ""),
	compatible("fastly_kvstores", ""),
	accountScoped("fastly_compute_acls", "fastly_acls", "acls", nil, "Renamed; the result shape is identical."),
	alertIntegration("datadog"),
	alertIntegration("jira"),
	alertIntegration("mailing_list"),
	alertIntegration("microsoft_teams"),
	alertIntegration("opsgenie"),
	alertIntegration("pagerduty"),
	alertIntegration("slack"),
	alertIntegration("webhook"),
	accountScoped("fastly_ngwaf_account_lists", "fastly_ngwaf_lists", "lists", nil, "Renamed; the result shape is identical."),
	accountScoped("fastly_ngwaf_account_rules", "fastly_ngwaf_rules", "rules", nil, "Renamed; each rule also reports applies_to."),
	accountScoped("fastly_ngwaf_account_signals", "fastly_ngwaf_signals", "signals", dataSourceTagName,
		"Renamed; tag_name of each signal is read as reference_id."),
	workspaceScoped("fastly_ngwaf_redactions", "fastly_ngwaf_workspace_redactions", "redactions",
		"Renamed; redactions becomes a list."),
	workspaceScoped("fastly_ngwaf_thresholds", "fastly_ngwaf_workspace_thresholds", "thresholds",
		"Renamed; each threshold reports more fields."),
	workspaceScoped("fastly_ngwaf_virtual_patches", "fastly_ngwaf_workspace_virtual_patches", "virtual_patches",
		"Renamed; virtual_patches becomes a list and each patch reports a description."),
	compatible("fastly_ngwaf_workspace_lists", ""),
	compatible("fastly_ngwaf_workspace_rules", ""),
	{
		Legacy: "fastly_ngwaf_workspace_signals", Class: DataSourceRewritable,
		Mapping: DataSourceMapping{To: "fastly_ngwaf_workspace_signals", NestedAttributes: dataSourceTagName},
		Note:    "tag_name of each signal is read as reference_id.",
	},
	compatible("fastly_ngwaf_workspaces", ""),
	compatible("fastly_package_hash", ""),
	compatible("fastly_secretstores", ""),
	compatible("fastly_services", ""),
	compatible("fastly_staging_ips", ""),
	compatible("fastly_tls_activation", ""),
	compatible("fastly_tls_activation_ids", ""),
	compatible("fastly_tls_certificate", ""),
	compatible("fastly_tls_certificate_ids", ""),
	compatible("fastly_tls_configuration", "Also reports staging_ip."),
	compatible("fastly_tls_configuration_ids", ""),
	compatible("fastly_tls_domain", ""),
	compatible("fastly_tls_platform_certificate", ""),
	compatible("fastly_tls_platform_certificate_ids", ""),
	compatible("fastly_tls_private_key", ""),
	compatible("fastly_tls_private_key_ids", ""),
	compatible("fastly_tls_subscription", ""),
	compatible("fastly_tls_subscription_ids", ""),
	{
		Legacy: "fastly_tsig_keys", Class: DataSourceCompatible,
		Mapping: DataSourceMapping{To: "fastly_tsig_keys", RejectedArguments: []string{"total"}},
		Note:    "total is computed only; a data block that sets it blocks the migration.",
	},
	compatible("fastly_vcl_snippets", "Each snippet also reports dynamic."),
}

// DataSources returns the classification of every data source in the audited snapshot, sorted by name.
func (r *Registry) DataSources() []DataSourceEntry {
	entries := append([]DataSourceEntry(nil), dataSourceEntries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Legacy < entries[j].Legacy })
	return entries
}

// DataSourceMapping returns the mapping for a legacy data source that the
// migration can carry over.
func (r *Registry) DataSourceMapping(legacy string) (DataSourceMapping, bool) {
	for _, entry := range dataSourceEntries {
		if entry.Legacy == legacy && entry.Class != DataSourceBlocked {
			return entry.Mapping, true
		}
	}
	return DataSourceMapping{}, false
}

// DataSourceRewrites returns the mappings that need configuration edits, keyed by legacy type.
func (r *Registry) DataSourceRewrites() map[string]DataSourceMapping {
	rewrites := make(map[string]DataSourceMapping)
	for _, entry := range dataSourceEntries {
		if entry.Class != DataSourceBlocked && entry.Mapping.Rewrites(entry.Legacy) {
			rewrites[entry.Legacy] = entry.Mapping
		}
	}
	return rewrites
}
