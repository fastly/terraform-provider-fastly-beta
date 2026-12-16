package migrate

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
	result, err := New(compatibility.Default()).Plan(t.Context(), dir)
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
}

// The ACL and the Compute service that links it are renamed in the same run,
// so the resource_link reference must follow the ACL to its new type.
func TestComputeACLLinkedToComputeServiceMigration(t *testing.T) {
	fixture := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "compute_acl_resource_link", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	dir := t.TempDir()
	for _, name := range []string{"main.tf", "outputs.tf", ".terraform.lock.hcl"} {
		writeConfig(t, dir, name, fixture("before/"+name))
	}
	result, err := New(compatibility.Default()).Plan(t.Context(), dir)
	if err != nil || result.Blocked() {
		t.Fatalf("plan: %v, issues: %v, findings: %v", err, result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)
	if len(got) != 3 {
		t.Fatalf("expected 3 changed files, got %d: %v", len(got), slices.Collect(maps.Keys(got)))
	}
	for _, name := range []string{"main.tf", "outputs.tf", "migration.tf"} {
		if want := fixture("after/" + name); got[name] != want {
			t.Errorf("unexpected %s:\n%s\nwant:\n%s", name, got[name], want)
		}
	}
	wantMoves := []Move{
		{Module: ".", From: "fastly_compute_acl.example", To: "fastly_acl.example"},
		{Module: ".", From: "fastly_service_compute.demo", To: "fastly_service_compute_auto.demo"},
	}
	if !slices.Equal(result.Moves, wantMoves) {
		t.Fatalf("unexpected moves: %v", result.Moves)
	}
	requireStableAfterApply(t, dir, result)
}

func TestComputeACLMixedOwnership(t *testing.T) {
	rename := strings.NewReplacer(
		"example", "primary", "members", "owned",
		"192.0.2.0/24", "198.51.100.0/24", "2001:db8::/64", "2001:db8:1::/64",
	)
	_, history, found := strings.Cut(forgetFile(t, "migration.tf"), "\nmoved {")
	if !found {
		t.Fatal("missing parent move")
	}
	want := map[string]string{
		"managed.tf":   rename.Replace(aclFixture(t, "after/main.tf")),
		"outputs.tf":   rename.Replace(aclFixture(t, "after/outputs.tf")),
		"unmanaged.tf": forgetFile(t, "after.tf"),
		"migration.tf": rename.Replace(aclFixture(t, "after/migration.tf")) + "\nmoved {" + history,
	}
	for _, mode := range []string{"false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			source := forgetFile(t, "before.tf")
			if mode == "omitted" {
				source = strings.Replace(source, "  manage_entries = false\n", "", 1)
				if strings.Contains(source, "manage_entries") {
					t.Fatal("expected the unmanaged fixture to omit manage_entries")
				}
			}
			writeConfig(t, dir, "unmanaged.tf", source)
			writeConfig(t, dir, "managed.tf", rename.Replace(aclFixture(t, "before/main.tf")))
			writeConfig(t, dir, "outputs.tf", rename.Replace(aclFixture(t, "before/outputs.tf")))
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			result, err := New(compatibility.Default()).Plan(t.Context(), dir)
			if err != nil || result.Blocked() || len(result.Moves) != 3 || len(result.Analysis.CollectionForgets) != 1 ||
				result.Analysis.CollectionForgets[0].Name != "members" {
				t.Fatalf("expected both parents, managed move and unmanaged forget: %v, %v, %v", err, result.Issues, result.Analysis.Findings)
			}
			requireStableAfterApply(t, dir, result)
			if got := readConfigFiles(t, dir); !maps.Equal(got, want) {
				t.Fatalf("unexpected mixed ownership HCL:\n%v\nwant:\n%v", got, want)
			}
		})
	}
}

func TestComputeACLEntriesRejectsUnverifiedOwnership(t *testing.T) {
	source := aclFixture(t, "before/main.tf")
	change := func(old, replacement string) string {
		return strings.Replace(source, old, replacement, 1)
	}
	_, collection, found := strings.Cut(source, `resource "fastly_compute_acl_entries"`)
	if !found {
		t.Fatal("missing entries fixture")
	}
	second := `resource "fastly_compute_acl_entries"` + strings.Replace(collection, "members", "second", 1)
	for _, tc := range []struct{ name, hcl string }{
		{"unresolved", change("= true", "= var.owner")},
		{"variable default", change("= true", "= var.owner") + "variable \"owner\" { default = true }\n"},
		{"null mode", change("= true", "= null")},
		{"missing parent", change("example.id", "missing.id")},
		{"indexed parent", change("example.id", "example[0].id")},
		{"undeclared input", change(`name = "example"`, "name = var.acl_name")},
		{"unresolved entries", change(`"BLOCK"`, "var.action")},
		{"invalid action", change("BLOCK", "DROP")},
		{"noncanonical prefix", change("192.0.2.0", "192.0.2.1")},
		{"duplicate owner", source + second},
		{"mixed same parent", source + strings.Replace(second, "= true", "= false", 1)},
		{"target address occupied", source + "\nresource \"fastly_acl_entries\" \"members\" {}\n"},
		{"removed flag referenced", source + "\noutput \"owned\" { value = fastly_compute_acl_entries.members.manage_entries }\n"},
		{"indexed collection", change("manage_entries = true", "count = 1\n  manage_entries = true")},
		{"unhandled lifecycle", change("= true", "= true\n  lifecycle { ignore_changes = [entries] }")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", tc.hcl)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			requireBlockedACLWrite(t, dir)
		})
	}
}

func requireBlockedACLWrite(t *testing.T, dir string) {
	t.Helper()
	before := readConfigFiles(t, dir)
	result, err := New(compatibility.Default()).Plan(t.Context(), dir)
	if err != nil || !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("expected blocked plan: %v, %v", result, err)
	}
	if _, err := result.Apply(t.Context(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
		t.Fatal("blocked migration modified the project or reported success")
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
		{"empty name", `name = ""`, "the name of fastly_compute_acl.example must be a nonempty literal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", strings.Replace(source, name, tc.parentHCL, 1))
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			result, err := New(compatibility.Default()).Plan(t.Context(), dir)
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
	result, err := New(compatibility.Default()).Plan(t.Context(), dir)
	if err != nil || result.Blocked() {
		t.Fatalf("plan: %v, issues: %v, findings: %v", err, result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)["main.tf"]
	if !strings.Contains(got, "entries = var.prefixes") || !strings.Contains(got, "name = var.acl_name") {
		t.Fatalf("lost root input references: %s", got)
	}
}

func TestComputeACLEntriesSourceVersion(t *testing.T) {
	for _, version := range []string{"10.2.0", "20.0.0"} {
		t.Run(version, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", aclFixture(t, "before/main.tf"))
			writeConfig(t, dir, ".terraform.lock.hcl", strings.ReplaceAll(aclFixture(t, "before/.terraform.lock.hcl"), "10.3.0", version))
			result, err := New(compatibility.Default()).Plan(t.Context(), dir)
			if err != nil || !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("unsupported source version %s: %v, findings: %v", version, err, result.Analysis.Findings)
			}
		})
	}
}
