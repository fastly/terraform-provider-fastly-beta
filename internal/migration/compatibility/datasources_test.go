package compatibility

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	fastlyprovider "github.com/fastly/terraform-provider-fastly-beta/internal/provider"
)

// auditedDataSources is the audited data source snapshot. Every
// entry must be classified, so adding a data source to the snapshot without
// deciding how to migrate it fails here.
var auditedDataSources = []string{
	"fastly_ai_runtime_control_provider_connections",
	"fastly_ai_runtime_control_providers",
	"fastly_ai_runtime_control_virtual_keys",
	"fastly_api_security_discovered_operations",
	"fastly_api_security_operation_tags",
	"fastly_api_security_operations",
	"fastly_audit_log_event_mapping",
	"fastly_bot_management_bots",
	"fastly_bot_management_categories",
	"fastly_bot_management_workspace",
	"fastly_compute_acls",
	"fastly_configstores",
	"fastly_datacenters",
	"fastly_dictionaries",
	"fastly_dns_zones",
	"fastly_domains",
	"fastly_domains_v1",
	"fastly_ip_ranges",
	"fastly_kvstores",
	"fastly_ngwaf_account_lists",
	"fastly_ngwaf_account_rules",
	"fastly_ngwaf_account_signals",
	"fastly_ngwaf_alert_datadog_integration",
	"fastly_ngwaf_alert_jira_integration",
	"fastly_ngwaf_alert_mailing_list_integration",
	"fastly_ngwaf_alert_microsoft_teams_integration",
	"fastly_ngwaf_alert_opsgenie_integration",
	"fastly_ngwaf_alert_pagerduty_integration",
	"fastly_ngwaf_alert_slack_integration",
	"fastly_ngwaf_alert_webhook_integration",
	"fastly_ngwaf_redactions",
	"fastly_ngwaf_thresholds",
	"fastly_ngwaf_virtual_patches",
	"fastly_ngwaf_workspace_lists",
	"fastly_ngwaf_workspace_rules",
	"fastly_ngwaf_workspace_signals",
	"fastly_ngwaf_workspaces",
	"fastly_package_hash",
	"fastly_secretstores",
	"fastly_services",
	"fastly_staging_ips",
	"fastly_tls_activation",
	"fastly_tls_activation_ids",
	"fastly_tls_certificate",
	"fastly_tls_certificate_ids",
	"fastly_tls_configuration",
	"fastly_tls_configuration_ids",
	"fastly_tls_domain",
	"fastly_tls_platform_certificate",
	"fastly_tls_platform_certificate_ids",
	"fastly_tls_private_key",
	"fastly_tls_private_key_ids",
	"fastly_tls_subscription",
	"fastly_tls_subscription_ids",
	"fastly_tsig_keys",
	"fastly_vcl_snippets",
}

func targetDataSourceSchemas(t *testing.T) map[string]schema.Schema {
	t.Helper()
	p := fastlyprovider.New()
	schemas := make(map[string]schema.Schema)
	for _, factory := range p.DataSources(context.Background()) {
		ds := factory()
		var meta datasource.MetadataResponse
		ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "fastly"}, &meta)
		var resp datasource.SchemaResponse
		ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
		schemas[meta.TypeName] = resp.Schema
	}
	return schemas
}

func nestedAttributes(attr schema.Attribute) map[string]schema.Attribute {
	switch a := attr.(type) {
	case schema.ListNestedAttribute:
		return a.NestedObject.Attributes
	case schema.SetNestedAttribute:
		return a.NestedObject.Attributes
	case schema.SingleNestedAttribute:
		return a.Attributes
	}
	return nil
}

func TestDataSourceInventoryClassifiesEverySnapshotEntry(t *testing.T) {
	t.Parallel()
	var got []string
	for _, entry := range Default().DataSources() {
		got = append(got, entry.Legacy)
	}
	want := slices.Clone(auditedDataSources)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("inventory differs from the audited snapshot:\n got %v\nwant %v", got, want)
	}
}

func TestDataSourceMappingsMatchTargetProviderSchemas(t *testing.T) {
	t.Parallel()
	targets := targetDataSourceSchemas(t)
	for _, entry := range Default().DataSources() {
		t.Run(entry.Legacy, func(t *testing.T) {
			t.Parallel()
			if entry.Class == DataSourceBlocked {
				if _, registered := targets[entry.Legacy]; registered || entry.Note == "" {
					t.Fatalf("a blocked data source must be absent from the target and explain the remediation: %#v", entry)
				}
				if _, ok := Default().DataSourceMapping(entry.Legacy); ok {
					t.Fatal("a blocked data source must not have a mapping")
				}
				return
			}
			mapping := entry.Mapping
			target, registered := targets[mapping.To]
			if !registered {
				t.Fatalf("target data source %q is not registered", mapping.To)
			}
			if renamed := mapping.To != entry.Legacy; renamed {
				if _, stillThere := targets[entry.Legacy]; stillThere {
					t.Fatalf("%q exists in the target, so a rename would shadow it", entry.Legacy)
				}
				if entry.Class != DataSourceRewritable {
					t.Fatalf("a renamed data source must be rewritable: %#v", entry)
				}
			}
			for from, to := range mapping.Attributes {
				if _, ok := target.Attributes[to]; !ok {
					t.Errorf("%s is mapped to %s, which the target %s does not have", from, to, mapping.To)
				}
			}
			for parent, fields := range mapping.NestedAttributes {
				targetParent := parent
				if mapped, ok := mapping.Attributes[parent]; ok {
					targetParent = mapped
				}
				attr, ok := target.Attributes[targetParent]
				if !ok {
					t.Errorf("%s has no attribute %s", mapping.To, targetParent)
					continue
				}
				for _, to := range fields {
					if _, ok := nestedAttributes(attr)[to]; !ok {
						t.Errorf("%s.%s has no field %s", mapping.To, targetParent, to)
					}
				}
			}
			for parent, fields := range mapping.RemovedFields {
				attr, ok := target.Attributes[parent]
				if !ok {
					t.Errorf("%s has no attribute %s", mapping.To, parent)
					continue
				}
				for _, name := range fields {
					if _, still := nestedAttributes(attr)[name]; still {
						t.Errorf("%s.%s still has field %s, so reading it must not be blocked", mapping.To, parent, name)
					}
				}
			}
			for _, name := range mapping.Arguments {
				attr, ok := target.Attributes[name]
				if !ok || (!attr.IsRequired() && !attr.IsOptional()) {
					t.Errorf("argument %s must be configurable on %s", name, mapping.To)
				}
			}
			for _, name := range mapping.RejectedArguments {
				if attr, ok := target.Attributes[name]; ok && (attr.IsRequired() || attr.IsOptional()) {
					t.Errorf("argument %s is configurable on %s, so it must not be rejected", name, mapping.To)
				}
			}
		})
	}
}

func TestDataSourceClassificationDocumentListsEveryEntry(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "design", "migration-data-sources.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range Default().DataSources() {
		row := "| `" + entry.Legacy + "` | " + strings.ToUpper(string(entry.Class)[:1]) + string(entry.Class)[1:] + " |"
		if !strings.Contains(string(doc), row) {
			t.Errorf("docs/design/migration-data-sources.md is missing or misclassifies %s; expected a row starting %q", entry.Legacy, row)
		}
	}
}
