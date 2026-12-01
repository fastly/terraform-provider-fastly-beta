package migrate

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func snippetFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "snippets", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPlanSnippetGolden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := []string{"main.tf", "content.tf"}
	for _, name := range files {
		writeConfig(t, dir, name, snippetFixture(t, "legacy/"+name))
	}
	assets := []string{"vcl/main.vcl", "vcl/library.vcl", "vcl/dynamic.vcl"}
	for _, name := range assets {
		writeConfig(t, dir, name, snippetFixture(t, name))
	}
	result := newPlan(t, dir)
	if result.Blocked() || len(result.Moves) != 1 || len(result.Changes) != 3 {
		t.Fatalf("unexpected plan: moves=%v issues=%v findings=%v changes=%d", result.Moves, result.Issues, result.Analysis.Findings, len(result.Changes))
	}
	changed := changedFiles(result)
	for _, name := range files {
		if changed[name] != snippetFixture(t, "expected/"+name) {
			t.Errorf("incorrect migrated %s:\n%s", name, changed[name])
		}
	}
	move := changed["migration.tf"]
	if !strings.Contains(move, "from = fastly_service_vcl.demo") || !strings.Contains(move, "to   = fastly_service_cdn_auto.demo") ||
		strings.Contains(move, "fastly_service_dynamic_snippet_content") {
		t.Fatalf("unexpected move declarations:\n%s", move)
	}
	requireStableAfterApply(t, dir, result)
	for _, name := range assets {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != snippetFixture(t, name) {
			t.Fatalf("migration changed VCL file %s (read error %v)", name, err)
		}
	}
}

func TestPlanSnippetOwnership(t *testing.T) {
	t.Parallel()
	const collection = "{for s in fastly_service_vcl.demo.dynamicsnippet : s.name => s.snippet_id}"
	for _, tc := range []struct {
		name, inline, selector string
		blocked                bool
	}{
		{"external only", "", collection + `["dynamic-header"]`, false},
		{"null seed", "null", collection + `["dynamic-header"]`, false},
		{"inline only", `file("outside.vcl")`, "", false},
		{"same ID", `"private-marker"`, collection + `["dynamic-header"]`, true},
		{"empty is configured", `""`, collection + `["dynamic-header"]`, true},
		{"unknown content", "var.code", collection + `["dynamic-header"]`, true},
		{"unknown ID", `"private-marker"`, "var.external_id", true},
		{"distinct ID", `"private-marker"`, collection + `["other"]`, false},
		{"distinct lookup", `"private-marker"`, "lookup(" + collection + `, "other")`, false},
		{"distinct lookup with null default", `"private-marker"`, "lookup(" + collection + `, "other", null)`, false},
		{"same lookup with null default", `"private-marker"`, "lookup(" + collection + `, "dynamic-header", null)`, true},
		{"missing key falls back to inline ID", `"private-marker"`, "lookup(" + collection + `, "missing", ` + collection + `["dynamic-header"])`, true},
		{"unknown lookup default", `"private-marker"`, "lookup(" + collection + `, "missing", var.fallback_id)`, true},
		{"expanded lookup arguments", `"private-marker"`, "lookup(" + collection + `, "other", [null]...)`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			service := snippetFixture(t, "legacy/main.tf")
			if tc.inline != "" {
				service = strings.Replace(service, "priority = 110", "priority = 110\n    content = "+tc.inline, 1)
			}
			service = strings.Replace(service, "  dynamicsnippet {", "  dynamicsnippet {\n    name = \"other\"\n    type = \"recv\"\n  }\n\n  dynamicsnippet {", 1)
			writeConfig(t, dir, "main.tf", service)
			if tc.selector != "" {
				writeConfig(t, dir, "owner.tf", `resource "fastly_service_dynamic_snippet_content" "external" {
  service_id = fastly_service_vcl.demo.id
  content = "external"
  snippet_id = `+tc.selector+"\n}\n")
			}
			before := readConfigFiles(t, dir)
			result := newPlan(t, dir)
			if result.Blocked() != tc.blocked {
				t.Fatalf("blocked=%v, issues=%v findings=%v", result.Blocked(), result.Issues, result.Analysis.Findings)
			}
			if !tc.blocked {
				requireStableAfterApply(t, dir, result)
				return
			}
			found := false
			for _, f := range result.Analysis.Findings {
				if f.RuleID == "resource-service-dynamic-snippet-content" && strings.Contains(f.Message, "content may also be managed") {
					found = true
				}
				if strings.Contains(f.Message+f.Remediation, "private-marker") {
					t.Fatal("finding exposed inline content")
				}
			}
			if !found {
				t.Fatal("missing ownership finding")
			}
			if _, err := result.Apply(context.Background(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
				t.Fatal("blocked plan permitted a write")
			}
		})
	}
}

func TestPlanSnippetUnsafeProjections(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ from, to string }{
		{"each.value.snippet_id", "each.value.content"},
		{"s.name => s", "s.priority => s"},
		{`s.name == "dynamic-header"`, "s.priority > 0"},
		{`file("${path.module}/vcl/dynamic.vcl")`, "each.value.content"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", snippetFixture(t, "legacy/main.tf"))
			writeConfig(t, dir, "content.tf", strings.Replace(snippetFixture(t, "legacy/content.tf"), tc.from, tc.to, 1))
			result := newPlan(t, dir)
			if !result.Blocked() || len(result.Changes) != 0 {
				t.Fatal("unsafe projection produced a writable plan")
			}
		})
	}
}

func TestPlanSnippetFilteredOwners(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		blocked bool
	}{
		{"unrelated", false},
		{"dynamic-header", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			service := strings.Replace(snippetFixture(t, "legacy/main.tf"), "priority = 110", "priority = 110\n    content = var.seed", 1)
			writeConfig(t, dir, "main.tf", service)
			external := strings.Replace(snippetFixture(t, "legacy/content.tf"), `== "dynamic-header"`, `== "`+tc.name+`"`, 1)
			writeConfig(t, dir, "content.tf", external)
			result := newPlan(t, dir)
			if result.Blocked() != tc.blocked {
				t.Fatalf("blocked=%v, issues=%v findings=%v", result.Blocked(), result.Issues, result.Analysis.Findings)
			}
		})
	}
}

func TestPlanSnippetSharedName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := strings.Replace(snippetFixture(t, "legacy/main.tf"), `"static-header"`, `"dynamic-header"`, 1)
	writeConfig(t, dir, "main.tf", source)
	result := newPlan(t, dir)
	for _, finding := range result.Analysis.Findings {
		if result.Blocked() && strings.Contains(finding.Message, "Static and dynamic snippets share a name") {
			return
		}
	}
	t.Fatalf("missing shared-name blocker: %v", result.Analysis.Findings)
}
