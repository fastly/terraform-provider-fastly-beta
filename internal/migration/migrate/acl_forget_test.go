package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

const forgetFixture = "testdata/compute_acl_unmanaged"

func forgetFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(forgetFixture, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestUnmanagedComputeACLHandoff(t *testing.T) {
	for _, flag := range []string{"manage_entries = false", ""} {
		t.Run(flag, func(t *testing.T) {
			dir := t.TempDir()
			source := strings.Replace(forgetFile(t, "before.tf"), "manage_entries = false", flag, 1)
			writeConfig(t, dir, "main.tf", source)
			const output = `output "acl_id" { value = fastly_compute_acl.example.id }`
			writeConfig(t, dir, "outputs.tf", output)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			result, err := New(compatibility.Default()).Plan(t.Context(), dir)
			if err != nil || result.Blocked() || len(result.Moves) != 1 || result.Moves[0].To != "fastly_acl.example" ||
				len(result.Analysis.CollectionForgets) != 1 || result.Analysis.CollectionForgets[0].Name != "members" {
				t.Fatalf("single pass: %v, %v, %v", err, result.Issues, result.Analysis.Findings)
			}
			got := changedFiles(result)
			if len(got) != 3 || got["main.tf"] != forgetFile(t, "after.tf") || got["migration.tf"] != forgetFile(t, "migration.tf") ||
				!strings.Contains(got["outputs.tf"], "fastly_acl.example.id") {
				t.Fatalf("unexpected target HCL: %v", got)
			}
			var preview bytes.Buffer
			if err := WriteText(&preview, result); err != nil || !strings.Contains(preview.String(), "no longer populate it with the originally configured entries") ||
				!strings.Contains(preview.String(), "destroy = false") || strings.Contains(preview.String(), "192.0.2.") {
				t.Fatalf("unexpected preview: %v, %s", err, &preview)
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}

func TestUnmanagedComputeACLBlocksBeforeWriting(t *testing.T) {
	source := forgetFile(t, "before.tf")
	removal := "removed {\n  from = fastly_compute_acl_entries.members\n  lifecycle {\n    destroy = false\n  }\n}\n"
	for _, tc := range []struct{ name, hcl string }{
		{"unknown mode", strings.Replace(source, "= false", "= var.owner", 1)},
		{"output", source + "output \"entries\" { value = fastly_compute_acl_entries.members.entries }"},
		{"explicit resource reference", source + "output \"entries\" { value = resource.fastly_compute_acl_entries.members.id }"},
		{"dependency", source + "resource \"terraform_data\" \"x\" { depends_on = [fastly_compute_acl_entries.members] }"},
		{"existing move", source + "moved {\n from = fastly_compute_acl_entries.members\n to = fastly_acl_entries.members\n}"},
		{"parent collision", source + "resource \"fastly_acl\" \"example\" {}"},
		{"pre-existing removed", source + removal},
		{"unsafe removed", source + strings.Replace(removal, "false", "true", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", tc.hcl)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			requireBlockedACLWrite(t, dir)
		})
	}
}

func TestUnmanagedComputeACLRestoredDeclaration(t *testing.T) {
	for _, mode := range []string{"false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			source := forgetFile(t, "before.tf")
			if mode == "omitted" {
				source = strings.Replace(source, "  manage_entries = false\n", "", 1)
			}
			writeConfig(t, dir, "main.tf", source)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
			requireStableAfterApply(t, dir, newPlan(t, dir))

			// Restore just the legacy declaration file, leaving migration.tf intact.
			writeConfig(t, dir, "main.tf", source)
			result := newPlan(t, dir)
			var report strings.Builder
			if err := WriteText(&report, result); err != nil {
				t.Fatal(err)
			}
			const want = "migration.tf:16:10 A removed block already targets fastly_compute_acl_entries.members."
			if result.Analysis.Migratable() || !strings.Contains(report.String(), want) {
				t.Fatalf("expected a conflicting removal for the restored resource:\n%s", &report)
			}
			requireBlockedACLWrite(t, dir)
		})
	}
}
