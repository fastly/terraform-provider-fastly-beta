package rewrite

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func TestResourceReferenceTarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body   string
		wantSettings bool
		wantIndexed  bool
	}{
		{"no settings", `name = "demo"`, false, false},
		{"default_host", `default_host = "origin.example.com"`, true, false},
		{"default_ttl", `default_ttl = 7200`, true, false},
		{"http3", `http3 = true`, true, false},
		{"stale_if_error", `stale_if_error = true`, true, false},
		{"stale_if_error_ttl", `stale_if_error_ttl = 100`, true, false},
		{"explicit default value", `default_ttl = 3600`, true, false},
		{"null only", `default_host = null`, false, false},
		{"parenthesized null", `default_host = (null)`, false, false},
		{"null and configured", "default_host = null\n  http3 = true", true, false},
		{"count", "count = 2\n  http3 = true", true, true},
		{"for_each", `for_each = toset(["a"])`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := "resource \"fastly_service_vcl\" \"demo\" {\n  " + tc.body + "\n}\n"
			file, diags := hclsyntax.ParseConfig([]byte(src), "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			block := file.Body.(*hclsyntax.Body).Blocks[0]
			got := ResourceReferenceTarget("fastly_service_cdn_auto.demo", block)
			if got.To != "fastly_service_cdn_auto.demo" || got.Settings != tc.wantSettings || got.Indexed != tc.wantIndexed {
				t.Errorf("got %+v, want Settings=%v Indexed=%v", got, tc.wantSettings, tc.wantIndexed)
			}
		})
	}
}
