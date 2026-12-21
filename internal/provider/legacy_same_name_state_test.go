package provider

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Each resource below is upgraded from both v0 shapes: SDKv2 state, and state
// written by earlier Framework releases, which must pass through unchanged.

func upgradeLegacyStateDiagnostics(t *testing.T, typeName, raw string) []*tfprotov6.Diagnostic {
	t.Helper()
	resp, err := domainTestServer(t).UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{
		TypeName: typeName, Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(raw)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rpcHasError(resp.Diagnostics) {
		t.Fatalf("UpgradeResourceState succeeded, want an error")
	}
	return resp.Diagnostics
}

// assertNoSecretInDiagnostics fails if any diagnostic text contains secret.
func assertNoSecretInDiagnostics(t *testing.T, diags []*tfprotov6.Diagnostic, secret string) {
	t.Helper()
	for _, d := range diags {
		if strings.Contains(d.Summary+d.Detail, secret) {
			t.Fatalf("diagnostic exposes a sensitive value: %s: %s", d.Summary, d.Detail)
		}
	}
}

func stringMap(t *testing.T, attrs map[string]tftypes.Value, name string) map[string]string {
	t.Helper()
	if attrs[name].IsNull() {
		return nil
	}
	var values map[string]tftypes.Value
	if err := attrs[name].As(&values); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		var s string
		if err := v.As(&s); err != nil {
			t.Fatal(err)
		}
		out[k] = s
	}
	return out
}

func assertStringMap(t *testing.T, got, want map[string]string, name string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
}

func TestLegacyTSIGKeyStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_tsig_key", `{
		"id": "tsig-id",
		"algorithm": "hmac-sha256",
		"description": "",
		"name": "transfer",
		"secret": "c2VjcmV0"
	}`)
	if got := nestedString(t, attrs, "secret", "value"); got != "c2VjcmV0" {
		t.Fatalf("secret.value = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "id"); got != "tsig-id" {
		t.Fatalf("id = %q", got)
	}
	if _, ok := stringAttr(t, attrs, "description"); ok {
		t.Fatal("an empty legacy description must become null")
	}
}

func TestLegacyTSIGKeyImportedStateHasNoSecret(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_tsig_key", `{
		"id": "tsig-id", "algorithm": "hmac-sha256", "name": "transfer", "secret": ""
	}`)
	if !attrs["secret"].IsNull() {
		t.Fatal("an empty legacy secret must become a null secret object")
	}
}

func TestFrameworkTSIGKeyV0StateIsUnchanged(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_tsig_key", `{
		"id": "tsig-id", "algorithm": "hmac-sha256", "description": null,
		"name": "transfer", "secret": {"value": "c2VjcmV0"}
	}`)
	if got := nestedString(t, attrs, "secret", "value"); got != "c2VjcmV0" {
		t.Fatalf("secret.value = %q", got)
	}
}

func TestLegacyObjectStorageAccessKeyStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_object_storage_access_keys", `{
		"id": "AKID",
		"access_key_id": "AKID",
		"buckets": [],
		"description": "ci",
		"permission": "read-only-objects",
		"secret_key": "s3cr3t"
	}`)
	if got := nestedString(t, attrs, "authentication", "secret_key"); got != "s3cr3t" {
		t.Fatalf("authentication.secret_key = %q", got)
	}
	// SDKv2 stores [] only for an explicit empty list, which must match the
	// configuration, or the next plan replaces the key.
	var buckets []tftypes.Value
	if err := attrs["buckets"].As(&buckets); err != nil || buckets == nil || len(buckets) != 0 {
		t.Fatal("an empty legacy bucket list must stay an empty list")
	}
}

func TestLegacyObjectStorageAccessKeyImportedStateHasNoSecret(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_object_storage_access_keys", `{
		"id": "AKID", "access_key_id": "AKID", "description": "ci", "permission": "read-only-objects"
	}`)
	if !attrs["authentication"].IsNull() {
		t.Fatal("an access key without a legacy secret must have a null authentication object")
	}
}

func TestLegacyObjectStorageAccessKeyStateKeepsBuckets(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_object_storage_access_keys", `{
		"id": "AKID", "access_key_id": "AKID", "buckets": ["a", "b"],
		"description": "ci", "permission": "read-only-objects", "secret_key": "s3cr3t"
	}`)
	var buckets []tftypes.Value
	if err := attrs["buckets"].As(&buckets); err != nil || len(buckets) != 2 {
		t.Fatalf("buckets = %v (%v), want two entries", attrs["buckets"], err)
	}
}

func TestFrameworkObjectStorageAccessKeyV0StateIsUnchanged(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_object_storage_access_keys", `{
		"id": "AKID", "access_key_id": "AKID", "authentication": {"secret_key": "s3cr3t"},
		"buckets": [], "description": "ci", "permission": "read-only-objects"
	}`)
	if got := nestedString(t, attrs, "authentication", "secret_key"); got != "s3cr3t" {
		t.Fatalf("authentication.secret_key = %q", got)
	}
	var buckets []tftypes.Value
	if err := attrs["buckets"].As(&buckets); err != nil || buckets == nil || len(buckets) != 0 {
		t.Fatal("a Framework [] bucket list must stay an empty list")
	}
}

func TestLegacyTLSPrivateKeyStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_tls_private_key", `{
		"id": "key-id",
		"name": "example",
		"key_pem": "-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n",
		"created_at": "2026-12-01T00:00:00Z",
		"key_length": 2048,
		"key_type": "RSA",
		"public_key_sha1": "abc123",
		"replace": false
	}`)
	if got := nestedString(t, attrs, "private_key", "pem"); !strings.HasPrefix(got, "-----BEGIN PRIVATE KEY-----") {
		t.Fatalf("private_key.pem = %q", got)
	}
	var length big.Float
	if err := attrs["key_length"].As(&length); err != nil {
		t.Fatal(err)
	}
	if n, _ := length.Int64(); n != 2048 {
		t.Fatalf("key_length = %v", length.String())
	}
}

func TestFrameworkTLSPrivateKeyV0StateIsUnchanged(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_tls_private_key", `{
		"id": "key-id", "name": "example", "private_key": {"pem": "PEM"},
		"created_at": "2026-12-01T00:00:00Z", "key_length": 2048, "key_type": "RSA",
		"public_key_sha1": "abc123", "replace": false
	}`)
	if got := nestedString(t, attrs, "private_key", "pem"); got != "PEM" {
		t.Fatalf("private_key.pem = %q", got)
	}
}

const legacyDashboardState = `{
	"id": "dash-id",
	"name": "Overview",
	"description": "",
	"dashboard_item": [{
		"id": "requests",
		"title": "Requests",
		"subtitle": "All requests",
		"span": 6,
		"data_source": [{"type": "stats.edge", "config": [{"metrics": ["requests"]}]}],
		"visualization": [{
			"type": "chart",
			"config": [{"calculation_method": "", "format": "requests", "plot_type": "line"}]
		}]
	}]
}`

func TestLegacyCustomDashboardStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_custom_dashboard", legacyDashboardState)
	if _, ok := stringAttr(t, attrs, "description"); ok {
		t.Fatal("an empty legacy description must become null")
	}
	var items []tftypes.Value
	if err := attrs["dashboard_item"].As(&items); err != nil || len(items) != 1 {
		t.Fatalf("dashboard_item = %v (%v)", attrs["dashboard_item"], err)
	}
	var item map[string]tftypes.Value
	if err := items[0].As(&item); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"key": "requests", "id": "requests", "title": "Requests"} {
		if got, _ := stringAttr(t, item, name); got != want {
			t.Fatalf("dashboard_item.%s = %q, want %q", name, got, want)
		}
	}

	var viz []tftypes.Value
	if err := item["visualization"].As(&viz); err != nil || len(viz) != 1 {
		t.Fatalf("visualization = %v (%v)", item["visualization"], err)
	}
	var vizObject map[string]tftypes.Value
	if err := viz[0].As(&vizObject); err != nil {
		t.Fatal(err)
	}
	var vizConfigs []tftypes.Value
	if err := vizObject["config"].As(&vizConfigs); err != nil || len(vizConfigs) != 1 {
		t.Fatalf("visualization.config = %v", err)
	}
	var config map[string]tftypes.Value
	if err := vizConfigs[0].As(&config); err != nil {
		t.Fatal(err)
	}
	if _, ok := stringAttr(t, config, "calculation_method"); ok {
		t.Fatal("an empty legacy calculation_method must become null")
	}
	if got, _ := stringAttr(t, config, "format"); got != "requests" {
		t.Fatalf("format = %q", got)
	}
}

func TestFrameworkCustomDashboardV0StateKeepsKeys(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_custom_dashboard", `{
		"id": "dash-id", "name": "Overview", "description": "",
		"dashboard_item": [{
			"key": "my-key", "id": "api-id", "title": "Requests", "subtitle": "All", "span": 4,
			"data_source": [{"type": "stats.edge", "config": [{"metrics": ["requests"]}]}],
			"visualization": [{"config": [{"calculation_method": null, "format": "number", "plot_type": "line"}]}]
		}]
	}`)
	var items []tftypes.Value
	if err := attrs["dashboard_item"].As(&items); err != nil || len(items) != 1 {
		t.Fatalf("dashboard_item = %v (%v)", attrs["dashboard_item"], err)
	}
	var item map[string]tftypes.Value
	if err := items[0].As(&item); err != nil {
		t.Fatal(err)
	}
	if got, _ := stringAttr(t, item, "key"); got != "my-key" {
		t.Fatalf("key = %q, want the Framework key unchanged", got)
	}
	if got, ok := stringAttr(t, attrs, "description"); !ok || got != "" {
		t.Fatal("an explicit empty Framework description must stay empty")
	}
}

func TestLegacyCustomDashboardItemWithoutIDFails(t *testing.T) {
	diags := upgradeLegacyStateDiagnostics(t, "fastly_custom_dashboard", strings.Replace(legacyDashboardState, `"id": "requests",`, "", 1))
	if !strings.Contains(diags[0].Detail, "dashboard item without an ID") || !strings.Contains(diags[0].Detail, "import") {
		t.Fatalf("diagnostic = %s", diags[0].Detail)
	}
}

func TestLegacyIntegrationStateSplitsSecrets(t *testing.T) {
	tests := map[string]struct {
		raw            string
		config         map[string]string
		authentication map[string]string
	}{
		"datadog": {
			raw:            `{"id": "int-id", "name": "dd", "description": "", "type": "datadog", "config": {"site": "datadoghq.eu", "apikey": "DDKEY"}}`,
			config:         map[string]string{"site": "datadoghq.eu"},
			authentication: map[string]string{"apikey": "DDKEY"},
		},
		"jira": {
			raw: `{"id": "int-id", "name": "jira", "type": "jiraissue", "config": {
				"baseurl": "https://example.atlassian.net", "username": "user@example.com",
				"projectkey": "ABC", "issuetype": "Bug", "token": "JIRATOKEN"}}`,
			config: map[string]string{
				"baseurl": "https://example.atlassian.net", "username": "user@example.com",
				"projectkey": "ABC", "issuetype": "Bug",
			},
			authentication: map[string]string{"token": "JIRATOKEN"},
		},
		"mailing list has no secrets": {
			raw:    `{"id": "int-id", "name": "ml", "type": "mailinglist", "config": {"address": "team@example.com"}}`,
			config: map[string]string{"address": "team@example.com"},
		},
		"webhook": {
			raw:            `{"id": "int-id", "name": "hook", "type": "webhook", "config": {"webhook": "https://example.com/hook"}}`,
			authentication: map[string]string{"webhook": "https://example.com/hook"},
		},
		"unrecognized keys stay sensitive": {
			raw:            `{"id": "int-id", "name": "dd", "type": "datadog", "config": {"site": "datadoghq.com", "extra": "UNKNOWN"}}`,
			config:         map[string]string{"site": "datadoghq.com"},
			authentication: map[string]string{"extra": "UNKNOWN"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			attrs := upgradeLegacyState(t, "fastly_integration", tt.raw)
			assertStringMap(t, stringMap(t, attrs, "config"), tt.config, "config")
			assertStringMap(t, stringMap(t, attrs, "authentication"), tt.authentication, "authentication")
		})
	}
}

// SDKv2 stores the API's "" whether description was omitted or set to "".
// The upgrade keeps it, and the provider plans an omitted description as "".
func TestLegacyIntegrationStateKeepsEmptyDescription(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_integration", `{
		"id": "int-id", "name": "dd", "description": "", "type": "datadog",
		"config": {"site": "datadoghq.eu", "apikey": "DDKEY"}
	}`)
	if got, ok := stringAttr(t, attrs, "description"); !ok || got != "" {
		t.Fatal("an empty legacy description must stay empty")
	}
}

func TestFrameworkIntegrationV0StateIsUnchanged(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_integration", `{
		"id": "int-id", "name": "dd", "description": null, "type": "datadog",
		"config": {"site": "datadoghq.eu", "custom": "kept"}, "authentication": {"apikey": "DDKEY"}
	}`)
	assertStringMap(t, stringMap(t, attrs, "config"), map[string]string{"site": "datadoghq.eu", "custom": "kept"}, "config")
	assertStringMap(t, stringMap(t, attrs, "authentication"), map[string]string{"apikey": "DDKEY"}, "authentication")
}

func TestSameNameUpgradeErrorsDoNotExposeSecrets(t *testing.T) {
	tests := map[string]struct {
		typeName, raw, secret string
	}{
		"tsig key without an ID":              {"fastly_tsig_key", `{"id": "", "secret": "TSIGSECRET"}`, "TSIGSECRET"},
		"access key without an ID":            {"fastly_object_storage_access_keys", `{"secret_key": "S3SECRET"}`, "S3SECRET"},
		"private key without an ID":           {"fastly_tls_private_key", `{"key_pem": "PEMSECRET"}`, "PEMSECRET"},
		"integration with a malformed config": {"fastly_integration", `{"id": "int-id", "type": "datadog", "config": "APIKEYSECRET"}`, "APIKEYSECRET"},
		"tsig key with a mistyped attribute":  {"fastly_tsig_key", `{"id": "tsig-id", "name": ["TSIGNAME"], "secret": "TSIGSECRET"}`, "TSIGSECRET"},
		"access key with an undecodable secret": {"fastly_object_storage_access_keys", `{
			"id": "AKID", "access_key_id": "AKID", "description": "ci", "permission": "read-only-objects",
			"secret_key": {"value": "S3SECRET"}}`, "S3SECRET"},
		"tsig key with an undecodable secret": {"fastly_tsig_key", `{
			"id": "tsig-id", "name": "transfer", "algorithm": "hmac-sha256", "secret": ["TSIGSECRET"]}`, "TSIGSECRET"},
		"private key with an undecodable key_pem": {"fastly_tls_private_key", `{
			"id": "key-id", "name": "example", "key_pem": ["PEMSECRET"]}`, "PEMSECRET"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			diags := upgradeLegacyStateDiagnostics(t, tt.typeName, tt.raw)
			assertNoSecretInDiagnostics(t, diags, tt.secret)
			if !strings.Contains(diags[0].Detail, "Back up the state first") ||
				!strings.Contains(diags[0].Detail, "terraform state rm") || !strings.Contains(diags[0].Detail, "import") ||
				strings.Contains(diags[0].Detail, "removed") {
				t.Fatalf("diagnostic has no recovery steps: %s", diags[0].Detail)
			}
		})
	}
}

func TestLegacyServiceComputeStateIsRejectedByExplicitResource(t *testing.T) {
	diags := upgradeLegacyStateDiagnostics(t, "fastly_service_compute", `{
		"id": "svc-id", "name": "app", "comment": "Managed by Terraform", "activate": true,
		"active_version": 3, "cloned_version": 3, "force_destroy": false, "reuse": false,
		"package": [{"filename": "pkg.tar.gz", "source_code_hash": "abc"}]
	}`)
	for _, want := range []string{"fastly_service_compute_auto", "`moved` block", "manual migration"} {
		if !strings.Contains(diags[0].Detail, want) {
			t.Fatalf("diagnostic does not mention %q: %s", want, diags[0].Detail)
		}
	}
	// Terraform upgrades state before it processes a removed block, so this
	// same error would stop one.
	if strings.Contains(diags[0].Detail, "removed") {
		t.Fatalf("diagnostic suggests a removed block: %s", diags[0].Detail)
	}
}

func TestFrameworkServiceComputeV0StateIsUnchanged(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_service_compute", `{
		"id": "svc-id", "name": "app", "comment": null, "force_destroy": false, "reuse": false
	}`)
	if got, _ := stringAttr(t, attrs, "id"); got != "svc-id" {
		t.Fatalf("id = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "name"); got != "app" {
		t.Fatalf("name = %q", got)
	}
}
