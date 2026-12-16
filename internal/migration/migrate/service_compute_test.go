package migrate

import (
	"testing"
)

// An empty or null version_comment has no _auto equivalent and nothing to
// preserve, so the migration removes it and keeps the rest of the service.
func TestPlanComputeServiceRemovesEmptyVersionComment(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]string{"empty": `""`, "null": "null"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", `resource "fastly_service_compute" "demo" {
  name            = "demo"
  comment         = "managed by terraform"
  version_comment = `+value+`

  domain {
    name = "demo.example.com"
  }
}
`)
			result := newPlan(t, dir)
			if result.Blocked() {
				t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
			}
			main := changedFile(t, result, "main.tf")
			target := resourceBlocks(parseHCL(t, "main.tf", []byte(main)))["fastly_service_compute_auto.demo"]
			if target == nil {
				t.Fatalf("target resource missing:\n%s", main)
			}
			if target.Body.Attributes["version_comment"] != nil {
				t.Errorf("version_comment was not removed:\n%s", main)
			}
			for _, attr := range []string{"name", "comment"} {
				if target.Body.Attributes[attr] == nil {
					t.Errorf("%s was not preserved:\n%s", attr, main)
				}
			}
			if got := movedPairs(t, parseHCL(t, "migration.tf", []byte(changedFile(t, result, "migration.tf")))); len(got) != 1 ||
				got[0] != "fastly_service_compute.demo -> fastly_service_compute_auto.demo" {
				t.Errorf("moved blocks = %v", got)
			}
		})
	}
}
