package migrate

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// containsSensitiveConfiguration classifies schema fields and ACL entry
// expressions without evaluating them. If any recognized sensitive field
// occurs anywhere in the tree, omit every source diff: a literal may be
// repeated in a local, variable default, comment or neighboring context line.
// This is not a general-purpose secret detector for arbitrary user HCL.
func containsSensitiveConfiguration(files map[string][]byte) bool {
	var aclInputs []string
	requiredInputs := make(map[string]bool)
	for filename, source := range files {
		parsed, diagnostics := hclsyntax.ParseConfig(source, filename, hcl.Pos{Line: 1, Column: 1})
		if diagnostics.HasErrors() || parsed == nil {
			return true
		}
		body, ok := parsed.Body.(*hclsyntax.Body)
		if !ok || sensitiveBody(body, "") {
			return true
		}
		// ACL prefixes can appear in removed lines, context or a variable
		// default in another file. Only the root module can supply an input
		// directly from outside the source tree.
		root := filepath.Dir(filename) == "."
		for _, block := range body.Blocks {
			if root && block.Type == "variable" && len(block.Labels) == 1 {
				name := block.Labels[0]
				_, duplicate := requiredInputs[name]
				requiredInputs[name] = !duplicate && block.Body.Attributes["default"] == nil
			}
			if block.Type == "resource" && len(block.Labels) == 2 {
				switch block.Labels[0] {
				case "fastly_service_dictionary_items", "fastly_configstore_entries", "fastly_configstore_items", "fastly_service_acl_entries", "fastly_service_cdn_acl_entries":
					return true
				}
			}
			if block.Type != "resource" || len(block.Labels) != 2 ||
				(block.Labels[0] != "fastly_compute_acl_entries" && block.Labels[0] != "fastly_acl_entries") {
				continue
			}
			entries := block.Body.Attributes["entries"]
			if entries == nil {
				continue
			}
			if obj, ok := entries.Expr.(*hclsyntax.ObjectConsExpr); ok && len(obj.Items) == 0 {
				continue
			}
			tr, diags := hcl.AbsTraversalForExpr(entries.Expr)
			if !root || diags.HasErrors() || len(tr) != 2 || tr.RootName() != "var" {
				return true
			}
			input, ok := tr[1].(hcl.TraverseAttr)
			if !ok {
				return true
			}
			aclInputs = append(aclInputs, input.Name)
		}
	}
	for _, name := range aclInputs {
		if !requiredInputs[name] {
			return true
		}
	}
	return false
}

// sensitiveFieldsByKind lists credentials whose names are too generic to
// treat as sensitive in every block. Keys are resource types or nested
// block types.
var sensitiveFieldsByKind = map[string][]string{
	"fastly_ngwaf_alert_datadog_integration":         {"key"},
	"fastly_ngwaf_alert_jira_integration":            {"key"},
	"fastly_ngwaf_alert_microsoft_teams_integration": {"webhook"},
	"fastly_ngwaf_alert_opsgenie_integration":        {"key"},
	"fastly_ngwaf_alert_pagerduty_integration":       {"key"},
	"fastly_ngwaf_alert_slack_integration":           {"webhook"},
	"fastly_ngwaf_alert_webhook_integration":         {"webhook"},
	"fastly_service_healthcheck":                     {"headers"},
	"fastly_service_logging_sumologic":               {"url"},
	"healthcheck":                                    {"headers"},
}

// sensitiveBody reports whether body, a resource of type kind or a nested
// block of type kind, contains a recognized sensitive field.
func sensitiveBody(body hcl.Body, kind string) bool {
	// Fail closed if the parser ever supplies an unexpected or nil body.
	// A source preview must not be emitted when sensitivity cannot be checked.
	syntaxBody, ok := body.(*hclsyntax.Body)
	if !ok || syntaxBody == nil {
		return true
	}
	for name := range syntaxBody.Attributes {
		if sensitiveFieldName(name) || slices.Contains(sensitiveFieldsByKind[kind], name) {
			return true
		}
	}
	for _, block := range syntaxBody.Blocks {
		typ, child := block.Type, block.Type
		switch {
		case block.Type == "resource" && len(block.Labels) == 2:
			child = block.Labels[0]
		case block.Type == "dynamic":
			// A dynamic block generates blocks of its label's type, so check
			// it as that type. Its content body inherits the type below.
			if len(block.Labels) != 1 {
				return true
			}
			typ, child = block.Labels[0], block.Labels[0]
		case block.Type == "content":
			child = kind
		}
		if compatibility.IsTLSLoggingBlock(typ) || compatibility.IsStorageLoggingBlock(typ) || compatibility.IsRemainingCDNLoggingBlock(typ) || sensitiveFieldName(typ) || slices.Contains(sensitiveFieldsByKind[kind], typ) || sensitiveBody(block.Body, child) {
			return true
		}
	}
	return false
}

func sensitiveFieldName(name string) bool {
	switch name {
	case "ssl_client_key", "ssl_client_secrets", "iam_external_id",
		"ssl_ca_cert", "private_key", "authentication", "tls",
		"api_key", "api_token", "header_value", "password", "token", "secret", "sensitive", "share_key":
		return true
	}
	// The client certificate is public material; it must not match the
	// generic "_cert" suffix below.
	if name == "ssl_client_cert" {
		return false
	}
	// Cover conventional prefixed credential names used by logging and
	// integrations, without evaluating or inspecting their values.
	for _, suffix := range []string{"_key", "_secret", "_token", "_password", "_cert", "_credentials"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}
