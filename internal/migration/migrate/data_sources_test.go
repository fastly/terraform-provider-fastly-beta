package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Data sources that are renamed in the target provider must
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
  input      = data.fastly_compute_acls.second.acls[*].id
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
		"input      = data.fastly_acls.second.acls[*].id":                     consumers,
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

func TestPlanAlertIntegrationDataSourceRenamesTypeAndResultAttribute(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_ngwaf_alert_slack_integration" "slack" {
  workspace_id = var.workspace_id
}

output "ids" {
  value = [for alert in data.fastly_ngwaf_alert_slack_integration.slack.slack_alerts : alert.id]
}

output "workspace" {
  value = data.fastly_ngwaf_alert_slack_integration.slack.workspace_id
}

output "other" {
  value = local.slack_alerts
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)["main.tf"]
	for _, want := range []string{
		`data "fastly_ngwaf_workspace_alert_slack_integrations" "slack" {`,
		"workspace_id = var.workspace_id",
		"for alert in data.fastly_ngwaf_workspace_alert_slack_integrations.slack.alerts : alert.id",
		"value = data.fastly_ngwaf_workspace_alert_slack_integrations.slack.workspace_id",
		"value = local.slack_alerts",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanSignalsDataSourcesRenameTagNameInEveryReadForm(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ declaration, ref string }{
		"account signals": {`data "fastly_ngwaf_account_signals" "all" {}`, "data.fastly_ngwaf_account_signals.all"},
		"workspace":       {`data "fastly_ngwaf_workspace_signals" "all" {}`, "data.fastly_ngwaf_workspace_signals.all"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", tc.declaration+`

locals {
  by_iterator = [for s in `+tc.ref+`.signals : s.tag_name]
  by_map      = { for s in `+tc.ref+`.signals : s.tag_name => s.id if s.tag_name != "" }
  by_splat    = `+tc.ref+`.signals[*].tag_name
  names       = [for s in `+tc.ref+`.signals : s.name]
  unrelated   = [for s in var.other : s.tag_name]
  plain       = { tag_name = "kept" }.tag_name
  by_key      = `+tc.ref+`.signals[*]["tag_name"]
  by_key_loop = [for s in `+tc.ref+`.signals : s["tag_name"]]
  by_ws_key   = [for s in `+tc.ref+`.signals : s[ "tag_name" ]]
  by_one      = one(`+tc.ref+`.signals).tag_name
  shadowed    = [for data in var.objects : [for s in data.fastly_ngwaf_workspace_signals.all.signals : s.tag_name]]
}
`)
			result := newPlan(t, dir)
			if result.Blocked() {
				t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
			}
			target := strings.Replace(tc.ref, "fastly_ngwaf_account_signals", "fastly_ngwaf_signals", 1)
			got := changedFiles(result)["main.tf"]
			for _, want := range []string{
				"[for s in " + target + ".signals : s.reference_id]",
				"{ for s in " + target + ".signals : s.reference_id => s.id if s.reference_id != \"\" }",
				target + ".signals[*].reference_id",
				target + `.signals[*]["reference_id"]`,
				"s[\"reference_id\"]]",
				`s[ "reference_id" ]`,
				"one(" + target + ".signals).reference_id",
				"in data.fastly_ngwaf_workspace_signals.all.signals : s.tag_name]]",
				"[for s in " + target + ".signals : s.name]",
				"[for s in var.other : s.tag_name]",
				`{ tag_name = "kept" }.tag_name`,
			} {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in:\n%s", want, got)
				}
			}
			// The iterator over var.other and the object literal's key and read are unrelated.
			if got := strings.Count(got, "tag_name"); got != 4 {
				t.Errorf("only the four unrelated tag_name uses may remain, found %d:\n%s", got, changedFiles(result)["main.tf"])
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}

func TestPlanRenamedDataSourceUnverifiedAttributeBlocksWithoutWriting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_ngwaf_account_lists" "all" {}

output "ok" {
  value = data.fastly_ngwaf_account_lists.all.lists
}

output "missing" {
  value = data.fastly_ngwaf_account_lists.all.total
}
`)
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("an unverified attribute must block and leave no edits: %#v", result)
	}
}

func TestPlanSameNameDataSourceRejectsArgumentsTheTargetNoLongerAccepts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_dns_zones" "all" {
  total = 10
}
`)
	result := newPlan(t, dir)
	if !result.Blocked() {
		t.Fatalf("setting a computed-only argument must block: %#v", result)
	}
}

func TestPlanNGWAFAccountDataSourcesRename(t *testing.T) {
	t.Parallel()
	for legacy, target := range map[string]string{
		"fastly_ngwaf_account_lists":   "fastly_ngwaf_lists",
		"fastly_ngwaf_account_rules":   "fastly_ngwaf_rules",
		"fastly_ngwaf_account_signals": "fastly_ngwaf_signals",
	} {
		t.Run(legacy, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			attribute := strings.TrimSuffix(strings.TrimPrefix(target, "fastly_ngwaf_"), "")
			writeConfig(t, dir, "main.tf", "data \""+legacy+"\" \"all\" {}\n\noutput \"x\" {\n  value = data."+legacy+".all."+attribute+"\n}\n")
			result := newPlan(t, dir)
			if result.Blocked() {
				t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
			}
			got := changedFiles(result)["main.tf"]
			if !strings.Contains(got, "data \""+target+"\" \"all\" {}") || !strings.Contains(got, "data."+target+".all."+attribute) ||
				strings.Contains(got, legacy) {
				t.Fatalf("not renamed:\n%s", got)
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}

func TestPlanDataSourceFixtureMatchesGolden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	legacy, err := filepath.Glob(filepath.Join("testdata", "data_sources", "legacy", "*.tf"))
	if err != nil || len(legacy) == 0 {
		t.Fatalf("no legacy fixtures: %v", err)
	}
	for _, path := range legacy {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeConfig(t, dir, filepath.Base(path), string(source))
	}
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	files := changedFiles(result)
	expected, err := filepath.Glob(filepath.Join("testdata", "data_sources", "expected", "*.tf"))
	if err != nil || len(expected) != len(legacy) {
		t.Fatalf("expected one golden file per fixture: %v %v", expected, err)
	}
	for _, path := range expected {
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := files[filepath.Base(path)]; got != string(want) {
			t.Errorf("%s differs from golden:\n%s", filepath.Base(path), got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanDataSourceBlockedFixtureReportsEveryProblemAndWritesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source, err := os.ReadFile(filepath.Join("testdata", "data_sources", "blocked", "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, dir, "main.tf", string(source))
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("fixture must block without edits: %#v", result)
	}
	if len(result.Analysis.Findings) != 1 || result.Analysis.Findings[0].Range.Start.Line != 10 {
		t.Fatalf("only the positional pops lookup on line 10 may block; the ACL splat is compatible: %#v", result.Analysis.Findings)
	}
}

func TestPlanDataSourceRenamesQuotedAttributeAfterInstanceSelector(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_ngwaf_alert_slack_integration" "slack" {
  count        = 1
  workspace_id = var.workspace_id
}

data "fastly_ngwaf_alert_webhook_integration" "hook" {
  for_each     = toset(["a"])
  workspace_id = var.workspace_id
}

output "counted" {
  value = data.fastly_ngwaf_alert_slack_integration.slack[0]["slack_alerts"]
}

output "keyed" {
  value = data.fastly_ngwaf_alert_webhook_integration.hook["a"]["webhook_alerts"]
}

output "plain" {
  value = data.fastly_ngwaf_alert_slack_integration.slack[0].workspace_id
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)["main.tf"]
	for _, want := range []string{
		`data.fastly_ngwaf_workspace_alert_slack_integrations.slack[0]["alerts"]`,
		`data.fastly_ngwaf_workspace_alert_webhook_integrations.hook["a"]["alerts"]`,
		`data.fastly_ngwaf_workspace_alert_slack_integrations.slack[0].workspace_id`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanDataSourceStringKeyIsInstanceSelectorOnlyForForEach(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "decl.tf", `data "fastly_ngwaf_alert_slack_integration" "each" {
  for_each     = toset(["slack_alerts", "prod"])
  workspace_id = var.workspace_id
}

data "fastly_ngwaf_alert_slack_integration" "single" {
  workspace_id = var.workspace_id
}
`)
	writeConfig(t, dir, "use.tf", `output "whole_instance" {
  value = data.fastly_ngwaf_alert_slack_integration.each["slack_alerts"]
}

output "other_instance" {
  value = data.fastly_ngwaf_alert_slack_integration.each["prod"]
}

output "instance_attribute" {
  value = data.fastly_ngwaf_alert_slack_integration.each["slack_alerts"]["slack_alerts"]
}

output "attribute" {
  value = data.fastly_ngwaf_alert_slack_integration.single["slack_alerts"]
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	got := changedFiles(result)["use.tf"]
	for _, want := range []string{
		`data.fastly_ngwaf_workspace_alert_slack_integrations.each["slack_alerts"]
`,
		`data.fastly_ngwaf_workspace_alert_slack_integrations.each["prod"]
`,
		`data.fastly_ngwaf_workspace_alert_slack_integrations.each["slack_alerts"]["alerts"]`,
		`data.fastly_ngwaf_workspace_alert_slack_integrations.single["alerts"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanSignalsPositionalReadsBlockAndLeaveEverythingUntouched(t *testing.T) {
	t.Parallel()
	for name, expr := range map[string]string{
		"index":          `data.fastly_ngwaf_workspace_signals.all.signals[0].tag_name`,
		"index of whole": `data.fastly_ngwaf_workspace_signals.all.signals[0]`,
		"element":        `element(data.fastly_ngwaf_workspace_signals.all.signals, 0).tag_name`,
		"tolist":         `tolist(data.fastly_ngwaf_workspace_signals.all.signals)[0].tag_name`,
		"identity for":   `[for s in data.fastly_ngwaf_workspace_signals.all.signals : s][0].tag_name`,
		"key variable":   `[for i, s in data.fastly_ngwaf_workspace_signals.all.signals : i]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", `data "fastly_ngwaf_workspace_signals" "all" {}

output "first" {
  value = `+expr+`
}
`)
			before := readConfigFiles(t, dir)
			result := newPlan(t, dir)
			if !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("a positional signals read must block: %#v", result)
			}
			var found bool
			for _, finding := range result.Analysis.Findings {
				if filepath.Base(finding.Range.Filename) == "main.tf" && finding.Range.Start.Line == 4 && strings.Contains(finding.Remediation, "signal.id") {
					found = true
				}
			}
			if !found {
				t.Fatalf("no finding at main.tf:4 pointing to an ID-based lookup: %#v", result.Analysis.Findings)
			}
			if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
				t.Fatalf("planning modified the project:\n%v\n%v", before, after)
			}
		})
	}
}

func TestPlanDataSourceOnlyModulesMoveToTargetProviderConstraint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 10.3"
    }
  }
}

module "child" {
  source = "./child"
}

data "fastly_compute_acls" "all" {}

output "acls" {
  value = data.fastly_compute_acls.all.acls
}
`)
	writeConfig(t, dir, "child/main.tf", `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 10.3"
    }
  }
}

data "fastly_ngwaf_account_lists" "all" {}

output "lists" {
  value = data.fastly_ngwaf_account_lists.all.lists
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	changed := changedFiles(result)
	for file, target := range map[string]string{"main.tf": "fastly_acls", "child/main.tf": "fastly_ngwaf_lists"} {
		got := changed[file]
		if !strings.Contains(got, `data "`+target+`" "all"`) {
			t.Errorf("%s: data source not renamed:\n%s", file, got)
		}
		if !strings.Contains(got, `version = ">= 20.0.0"`) || strings.Contains(got, "~> 10.3") {
			t.Errorf("%s: a module that needs the target provider must not keep the legacy constraint:\n%s", file, got)
		}
	}
	requireStableAfterApply(t, dir, result)
}

func TestPlanCompatibleDataSourceOnlyModuleKeepsLegacyConstraint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 10.3"
    }
  }
}

data "fastly_ip_ranges" "all" {}
`)
	result := newPlan(t, dir)
	if len(result.Changes) != 0 {
		t.Fatalf("a data source that needs no rewrite must not change the provider constraint: %#v", result.Changes)
	}
}

func TestPlanRenamedDataSourceLookupIDBlocksButElementIDsMigrate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

resource "terraform_data" "replace_on_lookup" {
  triggers_replace = data.fastly_compute_acls.all.id
}
`)
	before := readConfigFiles(t, dir)
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("a read of the lookup id must block: %#v", result)
	}
	var found bool
	for _, finding := range result.Analysis.Findings {
		if filepath.Base(finding.Range.Filename) == "main.tf" && finding.Range.Start.Line == 4 && strings.Contains(finding.Message, ".id") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no finding at main.tf:4: %#v", result.Analysis.Findings)
	}
	if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
		t.Fatalf("planning modified the project:\n%v\n%v", before, after)
	}

	positive := t.TempDir()
	writeConfig(t, positive, "main.tf", `data "fastly_compute_acls" "all" {}

output "ids" {
  value = [for acl in data.fastly_compute_acls.all.acls : acl.id]
}

output "first_id" {
  value = one(data.fastly_compute_acls.all.acls).id
}

resource "terraform_data" "replace_on_acl_ids" {
  triggers_replace = data.fastly_compute_acls.all.acls[*].id
}
`)
	ready := newPlan(t, positive)
	if ready.Blocked() {
		t.Fatalf("element ids must still migrate: %#v %#v", ready.Issues, ready.Analysis.Findings)
	}
	got := changedFiles(ready)["main.tf"]
	for _, want := range []string{`data "fastly_acls" "all"`, "data.fastly_acls.all.acls[*].id", "acl in data.fastly_acls.all.acls : acl.id"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	requireStableAfterApply(t, positive, ready)
}

func TestPlanLocalAliasOfOrderChangingListBlocksPositionalReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

data "fastly_datacenters" "all" {}

locals {
  pops    = data.fastly_datacenters.all.pops
  ordered = tolist(data.fastly_datacenters.all.pops)
}

output "count" {
  value = length(local.pops)
}

output "codes" {
  value = [for pop in local.pops : pop.code]
}
`)
	writeConfig(t, dir, "outputs.tf", `output "first_pop" {
  value = local.pops[0].code
}

output "ordered_pop" {
  value = local.ordered[1]
}

output "by_position" {
  value = [for i, pop in local.pops : "${i}-${pop.code}"]
}
`)
	before := readConfigFiles(t, dir)
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("a positional read through a local must block: %#v", result)
	}
	lines := make(map[int]bool)
	for _, finding := range result.Analysis.Findings {
		if filepath.Base(finding.Range.Filename) == "outputs.tf" {
			lines[finding.Range.Start.Line] = true
		} else {
			t.Errorf("unexpected finding outside outputs.tf: %#v", finding)
		}
	}
	for _, line := range []int{2, 6, 10} {
		if !lines[line] {
			t.Errorf("no finding at outputs.tf:%d: %#v", line, result.Analysis.Findings)
		}
	}
	if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
		t.Fatalf("planning modified the project:\n%v\n%v", before, after)
	}

	ready := t.TempDir()
	writeConfig(t, ready, "main.tf", `data "fastly_datacenters" "all" {}

locals {
  pops = data.fastly_datacenters.all.pops
}

output "count" {
  value = length(local.pops)
}

output "codes" {
  value = [for pop in local.pops : pop.code]
}
`)
	if plan := newPlan(t, ready); plan.Blocked() {
		t.Fatalf("length and iteration of the local must still pass: %#v %#v", plan.Issues, plan.Analysis.Findings)
	}
}

func TestPlanVirtualKeysModelReadBlocksInEveryReadForm(t *testing.T) {
	t.Parallel()
	const keys = "data.fastly_ai_runtime_control_virtual_keys.all.virtual_keys"
	for name, expr := range map[string]string{
		"splat":     keys + "[*].model",
		"iterator":  "[for k in " + keys + " : k.model]",
		"index":     keys + "[0].model",
		"element":   "element(" + keys + ", 0).model",
		"quoted":    keys + `[*]["model"]`,
		"for value": "{ for k in " + keys + " : k.id => k.model }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", `data "fastly_ai_runtime_control_virtual_keys" "all" {}

output "models" {
  value = `+expr+`
}
`)
			before := readConfigFiles(t, dir)
			result := newPlan(t, dir)
			if !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("reading model must block: %#v", result)
			}
			var found bool
			for _, finding := range result.Analysis.Findings {
				if filepath.Base(finding.Range.Filename) == "main.tf" && finding.Range.Start.Line == 4 && strings.Contains(finding.Message, "model") {
					found = true
				}
			}
			if !found {
				t.Fatalf("no finding at main.tf:4: %#v", result.Analysis.Findings)
			}
			if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
				t.Fatalf("planning modified the project:\n%v\n%v", before, after)
			}
		})
	}
}

func TestPlanVirtualKeysOtherFieldReadsStillPass(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_ai_runtime_control_virtual_keys" "all" {}

output "names" {
  value = data.fastly_ai_runtime_control_virtual_keys.all.virtual_keys[*].name
}
`)
	if result := newPlan(t, dir); result.Blocked() {
		t.Fatalf("blocked: %#v %#v", result.Issues, result.Analysis.Findings)
	}
}

func TestPlanPartiallyMigratedDataSourceDuplicateBlocksAcrossFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

output "legacy" {
  value = data.fastly_compute_acls.all.acls
}
`)
	writeConfig(t, dir, "lookups.tf", `data "fastly_acls" "all" {}

output "target" {
  value = data.fastly_acls.all.acls
}
`)
	before := readConfigFiles(t, dir)
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("a rename onto an existing declaration must block: %#v", result)
	}
	var found bool
	for _, finding := range result.Analysis.Findings {
		if filepath.Base(finding.Range.Filename) == "main.tf" && finding.Range.Start.Line == 1 && strings.Contains(finding.Message, "duplicate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no duplicate finding at main.tf:1: %#v", result.Analysis.Findings)
	}
	if after := readConfigFiles(t, dir); !mapsEqual(before, after) {
		t.Fatalf("planning modified the project:\n%v\n%v", before, after)
	}
}

func TestPlanDataSourceTargetDeclaredInAnotherModuleStillMigrates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `data "fastly_compute_acls" "all" {}

module "child" {
  source = "./child"
}

output "legacy" {
  value = data.fastly_compute_acls.all.acls
}
`)
	writeConfig(t, dir, "child/main.tf", `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

data "fastly_acls" "all" {}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("a declaration in another module must not collide: %#v %#v", result.Issues, result.Analysis.Findings)
	}
	if got := changedFiles(result)["main.tf"]; !strings.Contains(got, `data "fastly_acls" "all"`) {
		t.Fatalf("data source not renamed:\n%s", got)
	}
}
