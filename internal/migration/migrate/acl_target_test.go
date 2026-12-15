package migrate

import (
	"fmt"
	"strings"
	"testing"
)

func TestComputeACLTargetScope(t *testing.T) {
	const other = `resource "fastly_acl" "other" { name = "other" }
`
	const entries = `resource "fastly_acl_entries" %q {
  acl_id  = %s
  entries = {}
}
`
	// The legacy parent is named example. Its collection is named members.
	for _, tc := range []struct {
		name, label, aclID, blocker string
		managed, child              bool
	}{
		{"parent label on unrelated ACL", "example", "fastly_acl.other.id", "", true, false},
		{"child with same labels", "members", "fastly_acl.example.id", "", true, true},
		{"forget has no destination", "members", "fastly_acl.other.id", "", false, false},
		{"occupied collection", "members", "fastly_acl.other.id", "fastly_acl_entries.members is already occupied", true, false},
		{"same legacy parent", "another", "fastly_compute_acl.example.id", "already references the ACL", true, false},
		{"same target parent", "another", "fastly_acl.example.id", "already references the ACL", false, false},
		{"ambiguous parent", "another", "var.acl_id", "cannot verify", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := forgetFile(t, "before.tf")
			if tc.managed {
				source = aclFixture(t, "before/main.tf")
			}
			path := "existing.tf"
			existing := other + fmt.Sprintf(entries, tc.label, tc.aclID)
			if tc.child {
				source += "\nmodule \"child\" { source = \"./child\" }\n"
				path = "child/main.tf"
				existing = strings.ReplaceAll(existing, "other", "example")
			}
			if tc.aclID == "var.acl_id" {
				existing += "variable \"acl_id\" { type = string }\n"
			}
			writeConfig(t, dir, "main.tf", source)
			writeConfig(t, dir, path, existing)
			writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))

			result := newPlan(t, dir)
			if tc.blocker != "" {
				var report strings.Builder
				if err := WriteText(&report, result); err != nil {
					t.Fatal(err)
				}
				if result.Analysis.Migratable() || !strings.Contains(report.String(), tc.blocker) {
					t.Fatalf("missing analyzer blocker %q in %s", tc.blocker, report.String())
				}
				requireBlockedACLWrite(t, dir)
				return
			}
			if result.Blocked() || len(result.Moves)+len(result.Analysis.CollectionForgets) != 2 {
				t.Fatalf("unexpected migration: %+v, %+v", result.Analysis.Findings, result.Issues)
			}
			if _, changed := changedFiles(result)[path]; changed {
				t.Fatalf("unrelated resource in %s was modified", path)
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}
