package migrate

import (
	"io"
	"strings"
	"testing"
)

func TestComputeACLPreviewSensitivity(t *testing.T) {
	const (
		required = `variable "prefixes" { type = map(string) }`
		optional = `variable "prefixes" {
  type    = map(string)
  default = { "192.0.2.0/24" = "BLOCK" }
}`
		sensitive = `variable "prefixes" {
  type      = map(string)
  sensitive = true
}`
		inline = `{ "192.0.2.0/24" = "BLOCK" }`
	)
	head, _, found := strings.Cut(aclFixture(t, "before/main.tf"), "  entries = {")
	if !found {
		t.Fatal("fixture is missing entries")
	}
	for _, tc := range []struct {
		name, entries, variable string
		managed, hide           bool
	}{
		{"empty map", "{}", "", true, false},
		{"required input", "var.prefixes", required, true, false},
		{"forget required input", "var.prefixes", required, false, false},
		{"input with default", "var.prefixes", optional, true, true},
		{"sensitive input", "var.prefixes", sensitive, true, true},
		{"inline context", inline, "", true, true},
		{"deleted seed", inline, "", false, true},
		{"indirect seed", "local.prefixes", "locals { prefixes = " + inline + " }", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := head + "  entries = " + tc.entries + "\n}\n"
			if !tc.managed {
				source = strings.Replace(source, "manage_entries = true", "manage_entries = false", 1)
			}
			writeConfig(t, dir, "main.tf", source)
			if tc.variable != "" {
				writeConfig(t, dir, "variables.tf", tc.variable+"\n")
			}
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			result := newPlan(t, dir)
			if result.Blocked() || len(result.Analysis.SourceDigests) == 0 {
				t.Fatalf("expected verified ACL configuration: %v, %v", result.Analysis.Findings, result.Issues)
			}
			for _, render := range []func(io.Writer, Result) error{WriteText, WriteApplyPreview} {
				var out strings.Builder
				if err := render(&out, result); err != nil {
					t.Fatal(err)
				}
				text := out.String()
				if strings.Contains(text, "192.0.2.0") || strings.Contains(text, "HCL diff withheld") != tc.hide ||
					strings.Contains(text, "+++ b/main.tf") == tc.hide {
					t.Fatalf("unexpected preview:\n%s", text)
				}
			}
		})
	}
}

func TestComputeACLPreviewRetainsSourceCheck(t *testing.T) {
	dir := t.TempDir()
	source := aclFixture(t, "before/main.tf")
	writeConfig(t, dir, "main.tf", source)
	writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
	result := newPlan(t, dir)
	writeConfig(t, dir, "main.tf", strings.Replace(source, "manage_entries = true", "manage_entries = false", 1))
	if _, _, err := inspectFiles(t.Context(), result.Analysis); err == nil ||
		!strings.Contains(err.Error(), "configuration changed after collection ownership check") {
		t.Fatalf("expected changed ownership to invalidate the analysis, got %v", err)
	}
}
