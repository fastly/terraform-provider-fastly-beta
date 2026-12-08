package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

func aclFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "compute_acl_entries", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestComputeACLEntriesMigration(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.tf", "outputs.tf", ".terraform.lock.hcl"} {
		writeConfig(t, dir, name, aclFixture(t, "before/"+name))
	}
	result, err := New(compatibility.Default()).PlanWithLegacyPlan(context.Background(), dir, filepath.Join("testdata", "compute_acl_entries", "legacy-plan.json"))
	if err != nil || result.Blocked() {
		t.Fatalf("plan: %v, issues: %v, findings: %v", err, result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)
	for _, name := range []string{"main.tf", "outputs.tf", "migration.tf"} {
		if want := aclFixture(t, "after/"+name); got[name] != want {
			t.Errorf("unexpected %s:\n%s\nwant:\n%s", name, got[name], want)
		}
	}
	var preview bytes.Buffer
	if err := WriteText(&preview, result); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || len(result.Moves) != 2 || !strings.Contains(preview.String(), "externally added prefixes will remain unmanaged") || strings.Contains(preview.String(), "192.0.2.0") {
		t.Fatalf("unexpected preview: %s", preview.String())
	}
	requireStableAfterApply(t, dir, result)
	retry, err := New(compatibility.Default()).PlanWithLegacyPlan(context.Background(), dir, filepath.Join("testdata", "compute_acl_entries", "legacy-plan.json"))
	if err != nil || retry.Blocked() || len(retry.Changes) != 0 {
		t.Fatalf("retry with the same evidence: %v, issues: %v, findings: %v", err, retry.Issues, retry.Analysis.Findings)
	}
}

func TestComputeACLEntriesRejectsUnverifiedOwnership(t *testing.T) {
	source := aclFixture(t, "before/main.tf")
	plan := aclFixture(t, "legacy-plan.json")
	var duplicate struct {
		Format   string `json:"format_version"`
		Complete bool   `json:"complete"`
		Prior    struct {
			Values struct {
				Root struct {
					Resources []json.RawMessage `json:"resources"`
				} `json:"root_module"`
			} `json:"values"`
		} `json:"prior_state"`
		Changes []json.RawMessage `json:"resource_changes"`
	}
	if err := json.Unmarshal([]byte(plan), &duplicate); err != nil {
		t.Fatal(err)
	}
	addOwner := func(rs []json.RawMessage) []json.RawMessage {
		other := bytes.ReplaceAll(rs[1], []byte(".members"), []byte(".second_owner"))
		return append(rs, other)
	}
	duplicate.Changes = addOwner(duplicate.Changes)
	duplicate.Prior.Values.Root.Resources = addOwner(duplicate.Prior.Values.Root.Resources)
	ambiguous, err := json.Marshal(duplicate)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, hcl, evidence string
	}{
		{"two owners", source, string(ambiguous)},
		{"false", strings.ReplaceAll(source, "manage_entries = true", "manage_entries = false"), plan},
		{"omitted", strings.ReplaceAll(source, "manage_entries = true", ""), plan},
		{"unresolved", strings.ReplaceAll(source, "manage_entries = true", "manage_entries = var.manage"), plan},
		{"unresolved entries", strings.ReplaceAll(source, "\"BLOCK\"", "var.action"), plan},
		{"remote mismatch", strings.ReplaceAll(source, "\"BLOCK\"", "\"ALLOW\""), plan},
		{"different parent", strings.ReplaceAll(source, "name = \"example\"", "name = \"another\""), plan},
		{"wrong parent identity", source, strings.ReplaceAll(plan, `"compute_acl_id": "abc123"`, `"compute_acl_id": "other"`)},
		{"state ownership disabled", source, strings.ReplaceAll(plan, `"manage_entries": true`, `"manage_entries": false`)},
		{"missing evidence", source, ""},
		{"target address occupied", source + "\nresource \"fastly_acl_entries\" \"members\" {}\n", plan},
		{"removed flag referenced", source + "\noutput \"owned\" { value = fastly_compute_acl_entries.members.manage_entries }\n", plan},
		{"indexed collection", strings.Replace(source, "manage_entries = true", "count = 1\n  manage_entries = true", 1), plan},
		{"import in progress", source, strings.Replace(plan, `"change": {`, `"change": {"importing":{"id":"abc123"},`, 1)},
		{"dirty plan", source, strings.ReplaceAll(plan, "no-op", "update")},
		{"incomplete", source, strings.ReplaceAll(plan, `"complete": true`, `"complete": false`)},
		{"drift", source, strings.ReplaceAll(plan, `"complete": true`, `"resource_drift":[{}],"complete": true`)},
		{"unsupported schema", source, strings.ReplaceAll(plan, `"schema_version": 0`, `"schema_version": 1`)},
		{"unhandled lifecycle", strings.ReplaceAll(source, "manage_entries = true", "manage_entries = true\n  lifecycle { ignore_changes = [entries] }"), plan},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", tc.hcl)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			path := ""
			if tc.evidence != "" {
				path = filepath.Join(dir, "plan.json")
				writeConfig(t, dir, "plan.json", tc.evidence)
			}
			before := readConfigFiles(t, dir)
			result, err := New(compatibility.Default()).PlanWithLegacyPlan(context.Background(), dir, path)
			if err != nil || !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("expected blocked plan, got %v, %v", result, err)
			}
			var out bytes.Buffer
			if err := WriteText(&out, result); err != nil || !strings.Contains(out.String(), "fastly_compute_acl_entries.members") {
				t.Fatalf("missing resource diagnostic: %v, %s", err, out.String())
			}
			if _, err := result.Apply(context.Background(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
				t.Fatal("blocked write modified configuration or returned success")
			}
		})
	}
}

func TestComputeACLEntriesReportsParentBlocker(t *testing.T) {
	source := aclFixture(t, "before/main.tf")
	const (
		name   = `name = "example"`
		parent = "parent fastly_compute_acl.example"
	)
	for _, tc := range []struct {
		name, parentHCL, want string
	}{
		{"lifecycle", name + "\n  lifecycle { prevent_destroy = true }", parent + " has an unsupported lifecycle block"},
		{"depends_on", name + "\n  depends_on = []", parent + " has an unsupported attribute depends_on"},
		{"different name", `name = "other"`, "the name of " + parent + " does not match the refreshed plan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", strings.Replace(source, name, tc.parentHCL, 1))
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			evidence := filepath.Join("testdata", "compute_acl_entries", "legacy-plan.json")
			result, err := New(compatibility.Default()).PlanWithLegacyPlan(t.Context(), dir, evidence)
			if err != nil {
				t.Fatal(err)
			}
			if !result.Blocked() || len(result.Changes) != 0 {
				t.Fatal("expected a blocked plan with no file changes")
			}
			var out bytes.Buffer
			if err := WriteText(&out, result); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "fastly_compute_acl_entries.members: "+tc.want) {
				t.Fatalf("expected parent diagnostic %q in:\n%s", tc.want, out.String())
			}
		})
	}
}

func TestComputeACLEntriesPreservesRootInputReferences(t *testing.T) {
	dir := t.TempDir()
	source := aclFixture(t, "before/main.tf")
	start := strings.Index(source, "  entries = {")
	if start < 0 {
		t.Fatal("fixture is missing entries")
	}
	source = strings.Replace(source[:start], `name = "example"`, "name = var.acl_name", 1) + `  entries = var.prefixes
}

variable "prefixes" { type = map(string) }
variable "acl_name" { type = string }
`
	writeConfig(t, dir, "main.tf", source)
	writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
	evidence := strings.Replace(aclFixture(t, "legacy-plan.json"), `"complete": true`, `"complete": true,
  "variables": {"acl_name":{"value":"example"},"prefixes":{"value":{"192.0.2.0/24":"BLOCK","2001:db8::/64":"ALLOW"}}}`, 1)
	writeConfig(t, dir, "plan.json", evidence)
	planner := New(compatibility.Default())
	result, err := planner.PlanWithLegacyPlan(context.Background(), dir, filepath.Join(dir, "plan.json"))
	if err != nil || result.Blocked() {
		t.Fatalf("plan: %v, issues: %v, findings: %v", err, result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)["main.tf"]
	if !strings.Contains(got, "entries = var.prefixes") || !strings.Contains(got, "name = var.acl_name") {
		t.Fatalf("lost root input references: %s", got)
	}
	writeConfig(t, dir, "plan.json", strings.Replace(evidence, `"192.0.2.0/24":"BLOCK"`, `"192.0.2.0/24":"ALLOW"`, 1))
	result, err = planner.PlanWithLegacyPlan(context.Background(), dir, filepath.Join(dir, "plan.json"))
	if err != nil || !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("mismatched inputs must block migration: %v", err)
	}
}

func TestComputeACLEntriesSourceVersion(t *testing.T) {
	for _, version := range []string{"10.2.0", "20.0.0"} {
		t.Run(version, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", aclFixture(t, "before/main.tf"))
			writeConfig(t, dir, ".terraform.lock.hcl", strings.ReplaceAll(aclFixture(t, "before/.terraform.lock.hcl"), "10.3.0", version))
			result, err := New(compatibility.Default()).PlanWithLegacyPlan(context.Background(), dir, filepath.Join("testdata", "compute_acl_entries", "legacy-plan.json"))
			if err != nil || !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("unsupported source version %s: %v, findings: %v", version, err, result.Analysis.Findings)
			}
		})
	}
}
