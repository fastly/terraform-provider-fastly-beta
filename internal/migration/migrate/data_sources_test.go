package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SDKv2 data sources that are renamed in the target provider must
// be rewritten together with every expression that consumes them.

func TestPlanComputeACLsDataSourceRenamesDeclarationAndReferencesAcrossFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "providers.tf", `provider "fastly" {
  alias = "edge"
}
`)
	writeConfig(t, dir, "data.tf", `data "fastly_compute_acls" "all" {
  provider = fastly.edge
}

data "fastly_compute_acls" "second" {}
`)
	writeConfig(t, dir, "consumers.tf", `# data.fastly_compute_acls.all is described here but not referenced
output "names" {
  value = [for acl in data.fastly_compute_acls.all.acls : acl.name]
}

output "interpolated" {
  value = "${length(data.fastly_compute_acls.second.acls)} acls"
}

output "literal" {
  value = "data.fastly_compute_acls.all.acls is not a reference"
}

resource "terraform_data" "after" {
  depends_on = [data.fastly_compute_acls.all]
  input      = data.fastly_compute_acls.second.id
}
`)

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	files := changedFiles(result)
	data, consumers := files["data.tf"], files["consumers.tf"]

	for want, in := range map[string]string{
		`data "fastly_acls" "all" {`:                                          data,
		`data "fastly_acls" "second" {}`:                                      data,
		"provider = fastly.edge":                                              data,
		"for acl in data.fastly_acls.all.acls : acl.name":                     consumers,
		"${length(data.fastly_acls.second.acls)} acls":                        consumers,
		"depends_on = [data.fastly_acls.all]":                                 consumers,
		"input      = data.fastly_acls.second.id":                             consumers,
		`"data.fastly_compute_acls.all.acls is not a reference"`:              consumers,
		"# data.fastly_compute_acls.all is described here but not referenced": consumers,
	} {
		if !strings.Contains(in, want) {
			t.Errorf("missing %q in:\n%s", want, in)
		}
	}
	if strings.Contains(data, "fastly_compute_acls") {
		t.Errorf("legacy declaration survived:\n%s", data)
	}
	if _, touched := files["providers.tf"]; touched {
		t.Errorf("unrelated file was rewritten:\n%s", files["providers.tf"])
	}
	if got := strings.Count(consumers, "fastly_compute_acls"); got != 2 {
		t.Errorf("only the comment and the string literal may keep the legacy name, found %d occurrences:\n%s", got, consumers)
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanComputeACLsDataSourceRenamesInLocalModuleWithoutTouchingOtherModules(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

module "child" {
  source = "./child"
}

output "root" {
  value = data.fastly_compute_acls.all.acls
}
`)
	writeConfig(t, dir, "child/main.tf", `data "fastly_compute_acls" "all" {}

output "child" {
  value = data.fastly_compute_acls.all.acls
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	files := changedFiles(result)
	for _, file := range []string{"main.tf", "child/main.tf"} {
		got := files[file]
		if strings.Contains(got, "fastly_compute_acls") || strings.Count(got, "data.fastly_acls.all.acls") != 1 ||
			!strings.Contains(got, `data "fastly_acls" "all" {}`) {
			t.Errorf("%s not migrated consistently:\n%s", file, got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

// A same-name data source whose result shape is compatible must be left alone.
// pops changes from a list to a set, but order-independent consumers keep
// their meaning.
func TestPlanDatacentersOrderIndependentConsumersAreUnchanged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := `data "fastly_datacenters" "all" {}

locals {
  codes   = [for pop in data.fastly_datacenters.all.pops : pop.code]
  by_code = { for pop in data.fastly_datacenters.all.pops : pop.code => pop.name }
  count   = length(data.fastly_datacenters.all.pops)
}

output "sorted" {
  value = sort(local.codes)
}
`
	writeConfig(t, dir, "main.tf", source)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("compatible lookup must not block: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	if len(result.Changes) != 0 || len(result.Moves) != 0 {
		t.Fatalf("compatible lookup must produce no edits: %#v %#v", result.Changes, result.Moves)
	}
	requireStableAfterApply(t, dir, result)
	if got := readConfigFiles(t, dir)["main.tf"]; got != source {
		t.Fatalf("configuration changed:\n%s", got)
	}
}

func TestPlanDatacentersPositionalIndexBlocksAndLeavesEverythingUntouched(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

output "acls" {
  value = data.fastly_compute_acls.all.acls
}
`)
	writeConfig(t, dir, "pops.tf", `data "fastly_datacenters" "all" {}

output "first_pop" {
  value = data.fastly_datacenters.all.pops[0].code
}
`)
	before := readConfigFiles(t, dir)

	result := newPlan(t, dir)
	if !result.Blocked() {
		t.Fatalf("positional pops index must block: %#v", result)
	}
	if len(result.Changes) != 0 || len(result.Moves) != 0 {
		t.Fatalf("a blocked plan must not carry edits, including the otherwise-safe ACL rename: %#v %#v", result.Changes, result.Moves)
	}
	var found bool
	for _, finding := range result.Analysis.Findings {
		if filepath.Base(finding.Range.Filename) == "pops.tf" && finding.Range.Start.Line == 4 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no finding at pops.tf:4: %#v", result.Analysis.Findings)
	}
	if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
		t.Fatalf("planning modified the project:\n%v\n%v", before, after)
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("unexpected migration.tf: %v", err)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
