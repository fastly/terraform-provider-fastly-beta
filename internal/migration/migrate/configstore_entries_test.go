package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func configStoreFixture(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "configstore_entries", file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConfigStoreManagedGolden(t *testing.T) {
	dir := t.TempDir()
	source := strings.Replace(configStoreFixture(t, "managed.tf"), `name = "migration_store"`, "name = \"migration_store\"\n  force_destroy = false", 1)
	writeConfig(t, dir, "main.tf", source)
	writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
	writeConfig(t, dir, "outputs.tf", `output "values" { value = fastly_configstore_entries.example.entries }`)
	p := newPlan(t, dir)
	files := changedFiles(p)
	if p.Blocked() || len(p.Moves) != 1 || files["main.tf"] != configStoreFixture(t, "after.tf") || files["migration.tf"] != configStoreFixture(t, "moved.tf") || files["outputs.tf"] != `output "values" { value = fastly_configstore_items.example.items }` {
		t.Fatalf("unexpected managed migration: %v, %v", p.Issues, p.Analysis.Findings)
	}
	requireStableAfterApply(t, dir, p)
}

func TestConfigStoreUnsafeOwnership(t *testing.T) {
	source := configStoreFixture(t, "managed.tf")
	const header = `resource "fastly_configstore_entries"`
	_, body, ok := strings.Cut(source, header)
	if !ok {
		t.Fatal("missing legacy collection fixture")
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"unknown", "= true", "= var.owner"},
		{"unknown parent", "fastly_configstore.store.id", "var.id"},
		{"unsupported parent policy", `name = "migration_store"`, "name = \"migration_store\"\n force_destroy = true"},
		{"reference to changed identifier", source, source + "output \"id\" { value = fastly_configstore_entries.example.id }"},
		{"duplicate owner", source, source + strings.Replace(header+body, `"example"`, `"other"`, 1)},
		{"occupied parent", source, source + "resource \"fastly_configstore_items\" \"other\" {\n store_id = fastly_configstore.store.id\n items = {}\n}"},
		{"forgotten reference", source, strings.Replace(source, "= true", "= false", 1) + "output \"dangling\" { value = fastly_configstore_entries.example.entries }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", strings.Replace(source, tc.old, tc.replacement, 1))
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			requireBlockedACLWrite(t, dir)
		})
	}
}

func TestConfigStoreForgetGolden(t *testing.T) {
	for _, mode := range []string{"false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ownership := ""
			if mode == "false" {
				ownership = "  manage_entries = false\n"
			}
			source := strings.Replace(configStoreFixture(t, "managed.tf"), "  manage_entries = true\n", ownership, 1)
			writeConfig(t, dir, "main.tf", source)
			lock := aclFixture(t, "before/.terraform.lock.hcl")
			writeConfig(t, dir, ".terraform.lock.hcl", strings.Replace(lock, "10.3.0", "9.1.0", 1))
			requireBlockedACLWrite(t, dir)
			writeConfig(t, dir, ".terraform.lock.hcl", lock)
			result := newPlan(t, dir)
			files := changedFiles(result)
			if result.Blocked() || len(result.Moves) != 0 || files["main.tf"] != configStoreFixture(t, "parent.tf") || files["migration.tf"] != configStoreFixture(t, "forgotten.tf") {
				t.Fatalf("unexpected forget: %v, %v", result.Issues, result.Analysis.Findings)
			}
			requireStableAfterApply(t, dir, result)
			// A restored managed declaration cannot reuse an address being forgotten.
			writeConfig(t, dir, "main.tf", configStoreFixture(t, "managed.tf"))
			requireBlockedACLWrite(t, dir)
		})
	}
}
