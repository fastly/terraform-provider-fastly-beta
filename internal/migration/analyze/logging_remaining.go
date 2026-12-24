package analyze

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

// analyzeRemainingLoggingBlock rejects unreviewed source attributes and
// statically provable invalid configurations before generating HCL. Values
// of credentials (even literal values) must never appear in findings.
// Compute removes the VCL-only fields, so their values are not checked there.
func analyzeRemainingLoggingBlock(state *analysisState, block *hclsyntax.Block, vcl bool) {
	attrs := block.Body.Attributes
	reject := func(rng hcl.Range, name, instruction string) {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityError, Range: rng,
			Message:     fmt.Sprintf("Legacy %s option %q cannot be safely migrated.", block.Type, name),
			Remediation: instruction,
		})
	}
	known := func(name string) (cty.Value, bool) {
		attr := attrs[name]
		if attr == nil {
			return cty.NilVal, false
		}
		value, diags := attr.Expr.Value(nil)
		return value, !diags.HasErrors() && value.IsKnown()
	}
	present := func(name string) bool {
		if attrs[name] == nil {
			return false
		}
		value, ok := known(name)
		return !ok || !value.IsNull()
	}
	legacyField := compatibility.RemainingCDNLoggingLegacyField
	if !vcl {
		legacyField = compatibility.RemainingComputeLoggingLegacyField
	}
	for name, attr := range attrs {
		if !legacyField(block.Type, name) {
			reject(attr.NameRange, name, "Use the published SDKv2 flat endpoint attributes; target-only nested objects are not supported as legacy inputs.")
		}
	}
	// Only required fields that cannot be recovered from target defaults.
	required := map[string][]string{
		"logging_datadog":          {"name", "token"},
		"logging_ftp":              {"name", "address", "user", "password", "path"},
		"logging_sftp":             {"name", "address", "user", "path", "ssh_known_hosts"},
		"logging_loggly":           {"name", "token"},
		"logging_grafanacloudlogs": {"name", "user", "url", "index", "token"},
		"logging_scalyr":           {"name", "token"},
		"logging_newrelic":         {"name", "token"},
		"logging_newrelicotlp":     {"name", "token"},
		"logging_heroku":           {"name", "token", "url"},
		"logging_honeycomb":        {"name", "token", "dataset"},
		"logging_logshuttle":       {"name", "token", "url"},
		"logging_papertrail":       {"name", "address", "port"},
		"logging_sumologic":        {"name", "url"},
		"logging_fos":              {"name", "bucket_name", "region"},
	}
	for _, name := range required[block.Type] {
		if attrs[name] == nil {
			reject(block.TypeRange, name, "Supply the required legacy endpoint field before migration.")
			continue
		}
		if value, ok := known(name); ok && (value.IsNull() ||
			(value.Type() == cty.String && strings.TrimSpace(value.AsString()) == "")) {
			reject(attrs[name].NameRange, name, "Required values cannot be null or blank.")
		}
	}
	if block.Type == "logging_sftp" {
		hasCredential := func(name string) bool {
			value, ok := known(name)
			if !ok {
				return attrs[name] != nil
			}
			return !value.IsNull() && value.Type() == cty.String && value.AsString() != ""
		}
		if !hasCredential("password") && !hasCredential("secret_key") {
			reject(block.TypeRange, "password/secret_key", "Supply an SFTP password or SSH private key.")
		}
	}
	for _, name := range []string{"format", "format_version", "placement", "processing_region", "region", "message_type", "compression_codec", "gzip_level", "project_id", "timestamp_format", "port"} {
		value, ok := known(name)
		if !ok || value.IsNull() {
			continue
		}
		if !vcl && (name == "format" || name == "format_version" || name == "placement") {
			continue
		}
		switch name {
		case "format":
			if value.Type() != cty.String || strings.TrimSpace(value.AsString()) == "" {
				reject(attrs[name].NameRange, name, "Use a nonempty VCL format or omit it to preserve the exact SDKv2 default.")
			}
		case "placement":
			if value.Type() != cty.String || value.AsString() != "none" {
				reject(attrs[name].NameRange, name, `Only statically known placement = "none" is verified; expressions are checked by the target provider.`)
			}
		case "format_version":
			if !intBetween(value, 1, 2) {
				reject(attrs[name].NameRange, name, "Only VCL log format versions 1 and 2 are supported.")
			}
		case "processing_region":
			if value.Type() != cty.String || !slices.Contains([]string{"none", "us", "eu"}, value.AsString()) {
				reject(attrs[name].NameRange, name, "Valid processing regions are none, us and eu.")
			}
		case "region":
			var allowed []string
			switch block.Type {
			case "logging_datadog":
				allowed = []string{"US", "US3", "US5", "EU", "EU1", "AP1"}
			case "logging_scalyr", "logging_newrelic":
				allowed = []string{"US", "EU"}
			}
			if len(allowed) > 0 && (value.Type() != cty.String || !slices.Contains(allowed, value.AsString())) {
				reject(attrs[name].NameRange, name, "Use a region supported by the target logging endpoint.")
			}
		case "message_type":
			if value.Type() != cty.String || !slices.Contains([]string{"classic", "loggly", "logplex", "blank"}, value.AsString()) {
				reject(attrs[name].NameRange, name, "Use a message type supported by the target logging endpoint.")
			}
		case "compression_codec":
			if value.Type() != cty.String || !slices.Contains([]string{"gzip", "snappy", "zstd"}, value.AsString()) {
				reject(attrs[name].NameRange, name, "Use a compression codec supported by the Framework logging endpoint.")
			}
		case "project_id", "timestamp_format":
			if value.Type() != cty.String || value.AsString() == "" {
				reject(attrs[name].NameRange, name, "Supply a nonempty string or omit the attribute.")
			}
		case "port":
			if block.Type == "logging_papertrail" && !intBetween(value, 1, math.MaxInt64) {
				reject(attrs[name].NameRange, name, "Use a positive integer for the Papertrail port.")
			}
		case "gzip_level":
			if !intBetween(value, 0, 9) {
				reject(attrs[name].NameRange, name, "Omit gzip_level to use the default, or set a level between 0 and 9.")
			}
		}
	}
	if present("compression_codec") && present("gzip_level") {
		reject(attrs["gzip_level"].NameRange, "gzip_level",
			"Choose either a configured gzip_level or compression_codec, not both.")
	}
}

// intBetween reports whether value is an integer in [low, high]. Terraform
// converts a numeric string such as "6" for a number attribute, so both
// providers accept it.
func intBetween(value cty.Value, low, high int64) bool {
	number, err := convert.Convert(value, cty.Number)
	if err != nil || number.IsNull() || !number.AsBigFloat().IsInt() {
		return false
	}
	return number.GreaterThanOrEqualTo(cty.NumberIntVal(low)).True() &&
		number.LessThanOrEqualTo(cty.NumberIntVal(high)).True()
}
