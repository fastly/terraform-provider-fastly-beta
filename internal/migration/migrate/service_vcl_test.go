package migrate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

func parseHCL(t *testing.T, name string, src []byte) *hclsyntax.Body {
	t.Helper()
	file, diags := hclsyntax.ParseConfig(src, name, hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("%s is not valid HCL: %s\n%s", name, diags, src)
	}
	return file.Body.(*hclsyntax.Body)
}

func resourceBlocks(body *hclsyntax.Body) map[string]*hclsyntax.Block {
	out := map[string]*hclsyntax.Block{}
	for _, b := range body.Blocks {
		if b.Type == "resource" && len(b.Labels) == 2 {
			out[b.Labels[0]+"."+b.Labels[1]] = b
		}
	}
	return out
}

func movedPairs(t *testing.T, body *hclsyntax.Body) []string {
	t.Helper()
	var pairs []string
	for _, b := range body.Blocks {
		if b.Type != "moved" {
			continue
		}
		var from, to string
		for name, attr := range b.Body.Attributes {
			traversal, diags := hcl.AbsTraversalForExpr(attr.Expr)
			if diags.HasErrors() {
				t.Fatalf("moved.%s is not a static address: %s", name, diags)
			}
			var parts []string
			for _, step := range traversal {
				switch s := step.(type) {
				case hcl.TraverseRoot:
					parts = append(parts, s.Name)
				case hcl.TraverseAttr:
					parts = append(parts, s.Name)
				}
			}
			switch name {
			case "from":
				from = strings.Join(parts, ".")
			case "to":
				to = strings.Join(parts, ".")
			}
		}
		pairs = append(pairs, from+" -> "+to)
	}
	slices.Sort(pairs)
	return pairs
}

// The target resource keeps the Terraform label and every meta-argument, and
// the moved block addresses the whole resource, which also covers each
// count/for_each instance.
func TestPlanVCLServicePreservesLabelAndMetaArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		meta string
		keep string
	}{
		{"count", "count = 2", "count"},
		{"for_each", `for_each = toset(["a", "b"])`, "for_each"},
		{"provider", "provider = fastly.edge", "provider"},
		{"depends_on", "depends_on = [terraform_data.gate]", "depends_on"},
		{"lifecycle", "lifecycle {\n    prevent_destroy = true\n    ignore_changes = [comment]\n  }", "lifecycle"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", `resource "terraform_data" "gate" {}

resource "fastly_service_vcl" "demo" {
  name = "demo"
  `+tc.meta+`

  domain {
    name = "demo.example.com"
  }
}
`)
			result := newPlan(t, dir)
			if result.Blocked() {
				t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
			}

			var main, migration []byte
			for _, change := range result.Changes {
				switch change.Path {
				case "main.tf":
					main = change.After
				case "migration.tf":
					migration = change.After
				}
			}
			if main == nil || migration == nil {
				t.Fatalf("expected main.tf and migration.tf changes: %#v", result.Changes)
			}

			resources := resourceBlocks(parseHCL(t, "main.tf", main))
			if _, ok := resources["fastly_service_vcl.demo"]; ok {
				t.Fatal("legacy resource type was left behind")
			}
			target := resources["fastly_service_cdn_auto.demo"]
			if target == nil {
				t.Fatalf("label was not preserved:\n%s", main)
			}
			_, attr := target.Body.Attributes[tc.keep]
			blocks := false
			for _, b := range target.Body.Blocks {
				blocks = blocks || b.Type == tc.keep
			}
			if !attr && !blocks {
				t.Errorf("meta-argument %q was dropped:\n%s", tc.keep, main)
			}
			if _, ok := resources["terraform_data.gate"]; !ok {
				t.Error("unrelated resource was removed")
			}

			want := []string{"fastly_service_vcl.demo -> fastly_service_cdn_auto.demo"}
			if got := movedPairs(t, parseHCL(t, "migration.tf", migration)); !slices.Equal(got, want) {
				t.Errorf("moved blocks = %v, want %v", got, want)
			}
			if len(result.Moves) != 1 {
				t.Errorf("moves = %#v, want exactly one", result.Moves)
			}
		})
	}
}

func TestPlanVCLServiceKeepsSupportedTopLevelAttributes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name                   = "demo"
  comment                = "managed by terraform"
  force_destroy          = true
  reuse                  = true
  http3                  = true
  default_ttl            = 3600
  default_host           = "origin.example.com"
  stale_if_error         = true
  stale_if_error_ttl     = 43200
  activate               = true
  stage                  = false
  version_comment        = ""

  domain {
    name = "demo.example.com"
  }
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	body := parseHCL(t, "main.tf", result.Changes[0].After)
	target := resourceBlocks(body)["fastly_service_cdn_auto.demo"]
	if target == nil {
		t.Fatalf("target resource missing:\n%s", result.Changes[0].After)
	}
	for _, name := range []string{"name", "comment", "force_destroy", "reuse"} {
		if target.Body.Attributes[name] == nil {
			t.Errorf("top-level attribute %q was not preserved:\n%s", name, result.Changes[0].After)
		}
	}
	for _, name := range []string{"activate", "stage", "version_comment"} {
		if target.Body.Attributes[name] != nil {
			t.Errorf("lifecycle attribute %q must be removed once it is the default:\n%s", name, result.Changes[0].After)
		}
	}
}

// Lifecycle settings the automatic family cannot honor must stop the whole
// migration, naming the setting, before any file is touched.
func TestPlanVCLServiceRejectsUnsupportedLifecycle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, attrs string
		wantRule    string
	}{
		{"activate false", "activate = false", "activate"},
		{"stage true", "stage = true", "stage"},
		{"non-empty version_comment", `version_comment = "release 42"`, "version_comment"},
		{"activate from variable", "activate = var.activate", "activate"},
		{"stage from variable", "stage = var.stage", "stage"},
		{"version_comment from variable", "version_comment = var.comment", "version_comment"},
		{"both", "activate = false\n  stage = true", "stage"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := `resource "fastly_service_vcl" "demo" {
  name = "demo"
  ` + tc.attrs + `

  domain {
    name = "demo.example.com"
  }
}
`
			writeConfig(t, dir, "main.tf", source)
			result := newPlan(t, dir)
			if !result.Blocked() {
				t.Fatalf("lifecycle %q was accepted", tc.attrs)
			}
			if len(result.Changes) != 0 || len(result.Moves) != 0 {
				t.Fatalf("blocked plan still proposes work: changes=%#v moves=%#v", result.Changes, result.Moves)
			}
			var mentioned bool
			for _, finding := range result.Analysis.Findings {
				mentioned = mentioned || strings.Contains(finding.Message, tc.wantRule)
			}
			if !mentioned {
				t.Errorf("no finding names %q: %#v", tc.wantRule, result.Analysis.Findings)
			}
			if _, err := result.Apply(context.Background(), privateBackupDir(t)); err == nil {
				t.Fatal("Apply accepted a blocked plan")
			}
			got, err := os.ReadFile(filepath.Join(dir, "main.tf"))
			if err != nil || string(got) != source {
				t.Fatalf("main.tf changed (err=%v):\n%s", err, got)
			}
			if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
				t.Fatalf("migration.tf was created (err=%v)", err)
			}
		})
	}
}

// One unsupported service blocks every service in the project, so no file is
// rewritten and nothing is left half-migrated.
func TestPlanVCLServiceBlockedServiceLeavesSupportedServiceUntouched(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := `resource "fastly_service_vcl" "good" {
  name = "good"

  domain {
    name = "good.example.com"
  }
}
`
	bad := `resource "fastly_service_vcl" "bad" {
  name     = "bad"
  activate = false

  domain {
    name = "bad.example.com"
  }
}
`
	writeConfig(t, dir, "good.tf", good)
	writeConfig(t, dir, "bad.tf", bad)

	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 || len(result.Moves) != 0 {
		t.Fatalf("expected a fully blocked plan: %#v", result)
	}
	if _, err := result.Apply(context.Background(), privateBackupDir(t)); err == nil {
		t.Fatal("Apply accepted a blocked plan")
	}
	for file, want := range map[string]string{"good.tf": good, "bad.tf": bad} {
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(got) != want {
			t.Errorf("%s changed (err=%v):\n%s", file, err, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("migration.tf was created (err=%v)", err)
	}
}

// A null lifecycle attribute is the same as omitting it and is safe to drop.
func TestPlanVCLServiceAcceptsNullLifecycleAttributes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name            = "demo"
  version_comment = null

  domain {
    name = "demo.example.com"
  }
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	if strings.Contains(string(result.Changes[0].After), "version_comment") {
		t.Errorf("version_comment = null was kept:\n%s", result.Changes[0].After)
	}
}

// References to the service keep working because the label is preserved, and
// a second run finds nothing left to migrate.
func TestApplyVCLServiceKeepsReferencesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name = "demo"

  domain {
    name = "demo.example.com"
  }
}
`)
	writeConfig(t, dir, "consumers.tf", `output "service_id" {
  value = fastly_service_vcl.demo.id
}

output "active_version" {
  value = fastly_service_vcl.demo.active_version
}

resource "terraform_data" "consumer" {
  input      = fastly_service_vcl.demo.name
  depends_on = [fastly_service_vcl.demo]
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	if _, err := result.Apply(context.Background(), privateBackupDir(t)); err != nil {
		t.Fatal(err)
	}

	consumers, err := os.ReadFile(filepath.Join(dir, "consumers.tf"))
	if err != nil {
		t.Fatal(err)
	}
	parseHCL(t, "consumers.tf", consumers)
	if strings.Contains(string(consumers), "fastly_service_vcl") {
		t.Errorf("reference to the legacy type remains:\n%s", consumers)
	}
	for _, want := range []string{
		"fastly_service_cdn_auto.demo.id",
		"fastly_service_cdn_auto.demo.active_version",
		"fastly_service_cdn_auto.demo.name",
		"depends_on = [fastly_service_cdn_auto.demo]",
	} {
		if !strings.Contains(string(consumers), want) {
			t.Errorf("consumers.tf missing %q:\n%s", want, consumers)
		}
	}

	for _, name := range []string{"main.tf", "consumers.tf", "migration.tf"} {
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		parseHCL(t, name, src)
	}

	again := newPlan(t, dir)
	if again.Blocked() || len(again.Changes) != 0 || len(again.Moves) != 0 {
		t.Fatalf("second run is not a no-op: %#v", again)
	}
}

// Legacy top-level settings become the settings block, so a reference to one
// has a safe target once the state mover carries the value over.
func TestPlanVCLServiceRewritesSettingsReferences(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name               = "demo"
  default_host       = "origin.example.com"
  default_ttl        = 7200
  http3              = true
  stale_if_error     = true
  stale_if_error_ttl = 43200

  domain {
    name = "demo.example.com"
  }
}

output "default_host" {
  value = fastly_service_vcl.demo.default_host
}

output "default_ttl" {
  value = fastly_service_vcl.demo.default_ttl
}

output "http3" {
  value = fastly_service_vcl.demo.http3
}

output "stale_if_error" {
  value = fastly_service_vcl.demo.stale_if_error
}

output "stale_if_error_ttl" {
  value = fastly_service_vcl.demo.stale_if_error_ttl
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("settings references block the plan: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	main := changedFile(t, result, "main.tf")
	parseHCL(t, "main.tf", []byte(main))
	for _, want := range []string{
		"fastly_service_cdn_auto.demo.settings[0].default_host",
		"fastly_service_cdn_auto.demo.settings[0].default_ttl",
		"fastly_service_cdn_auto.demo.settings[0].http3",
		"fastly_service_cdn_auto.demo.settings[0].stale_if_error\n",
		"fastly_service_cdn_auto.demo.settings[0].stale_if_error_ttl",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("missing %q:\n%s", want, main)
		}
	}
	if strings.Contains(main, "fastly_service_vcl") {
		t.Errorf("reference to the legacy type remains:\n%s", main)
	}
}

// A setting written out at its default value is still configured, so a
// reference to it resolves to the settings block the migration keeps.
func TestPlanVCLServiceRewritesReferenceToExplicitDefaultSetting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name        = "demo"
  default_ttl = 3600
  http3       = false

  domain {
    name = "demo.example.com"
  }
}

output "ttl" {
  value = fastly_service_vcl.demo.default_ttl
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("plan blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	main := changedFile(t, result, "main.tf")
	parseHCL(t, "main.tf", []byte(main))
	if !strings.Contains(main, "fastly_service_cdn_auto.demo.settings[0].default_ttl") {
		t.Errorf("reference not rewritten:\n%s", main)
	}
	if !strings.Contains(main, "settings {") {
		t.Errorf("settings block missing:\n%s", main)
	}
}

// Both spellings of a statically null setting mean the setting is omitted: the
// attribute is dropped without creating a settings block, and a reference to it
// has no safe target.
func TestPlanVCLServiceTreatsStaticNullSettingsAsOmitted(t *testing.T) {
	t.Parallel()
	for _, spelling := range []string{"null", "(null)"} {
		for _, referenced := range []bool{false, true} {
			t.Run(spelling+"/referenced="+strconv.FormatBool(referenced), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				source := `resource "fastly_service_vcl" "demo" {
  name        = "demo"
  default_ttl = ` + spelling + `

  domain {
    name = "demo.example.com"
  }
}
`
				if referenced {
					source += `
output "ttl" {
  value = fastly_service_vcl.demo.default_ttl
}
`
				}
				writeConfig(t, dir, "main.tf", source)
				result := newPlan(t, dir)
				if referenced {
					if !result.Blocked() {
						t.Fatalf("reference to a null setting was accepted: %#v", result.Changes)
					}
					return
				}
				if result.Blocked() {
					t.Fatalf("plan blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
				}
				main := changedFile(t, result, "main.tf")
				parseHCL(t, "main.tf", []byte(main))
				if strings.Contains(main, "settings") || strings.Contains(main, "default_ttl") {
					t.Errorf("null setting was kept:\n%s", main)
				}
			})
		}
	}
}

// Only the Terraform reference may change. Custom VCL held in a heredoc or in a
// template file is customer content: it stays byte-for-byte intact, and the
// main flag stays with the block it was set on after the blocks are sorted.
func TestPlanVCLServiceKeepsCustomVCLWhileRewritingTemplateReference(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const heredoc = `sub vcl_recv {
  # $${escaped} %%{ escaped }
  set req.http.X-Origin = "$${var}";
  return(lookup);
}
`
	const template = `sub vcl_fetch {
  set beresp.ttl = ${ttl}s;
  # $${literal} %%{ keep }
}
`
	source := `resource "fastly_service_vcl" "other" {
  name        = "other"
  default_ttl = 7200

  domain {
    name = "other.example.com"
  }
}

resource "fastly_service_vcl" "demo" {
  name = "demo"

  domain {
    name = "demo.example.com"
  }

  vcl {
    name    = "zeta"
    main    = true
    content = <<-EOT
` + heredoc + `    EOT
  }

  vcl {
    name    = "alpha"
    main    = false
    content = templatefile("${path.module}/alpha.vcl.tftpl", {
      ttl = fastly_service_vcl.other.default_ttl
    })
  }
}
`
	writeConfig(t, dir, "main.tf", source)
	writeConfig(t, dir, "alpha.vcl.tftpl", template)

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("plan blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	main := changedFile(t, result, "main.tf")
	parseHCL(t, "main.tf", []byte(main))
	if !strings.Contains(main, "ttl = fastly_service_cdn_auto.other.settings[0].default_ttl") {
		t.Errorf("template argument was not rewritten:\n%s", main)
	}
	if !strings.Contains(main, heredoc) {
		t.Errorf("heredoc VCL changed:\n%s", main)
	}
	if strings.Contains(main, "fastly_service_vcl") {
		t.Errorf("reference to the old type remains:\n%s", main)
	}
	for _, change := range result.Changes {
		if filepath.Base(change.Path) == "alpha.vcl.tftpl" {
			t.Errorf("template file was rewritten: %#v", change)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "alpha.vcl.tftpl"))
	if err != nil || string(got) != template {
		t.Fatalf("template file changed (err=%v):\n%s", err, got)
	}

	body := parseHCL(t, "main.tf", []byte(main))
	demo := resourceBlocks(body)["fastly_service_cdn_auto.demo"]
	if demo == nil {
		t.Fatalf("migrated service missing:\n%s", main)
	}
	var mains []string
	for _, block := range demo.Body.Blocks {
		if block.Type != "custom_vcl" {
			continue
		}
		name := hclStringAttr(t, block, "name")
		if hclBoolAttr(t, block, "main") {
			mains = append(mains, name)
		}
	}
	if !slices.Equal(mains, []string{"zeta"}) {
		t.Errorf("main = true is on %v, want only zeta:\n%s", mains, main)
	}
}

// The target image_optimizer_default_settings block has no name, so the
// migration removes it and keeps every other attribute, including expressions.
func TestPlanVCLServiceRemovesImageOptimizerDefaultSettingsName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `variable "jpeg_quality" {
  type = number
}

resource "fastly_service_vcl" "demo" {
  name = "demo"

  domain {
    name = "demo.example.com"
  }

  image_optimizer_default_settings {
    name          = "defaults"
    resize_filter = "lanczos3"
    webp          = true
    jpeg_quality  = var.jpeg_quality
  }
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: issues=%#v findings=%#v", result.Issues, result.Analysis.Findings)
	}
	main := changedFile(t, result, "main.tf")
	target := resourceBlocks(parseHCL(t, "main.tf", []byte(main)))["fastly_service_cdn_auto.demo"]
	if target == nil {
		t.Fatalf("target resource missing:\n%s", main)
	}
	var settings *hclsyntax.Block
	for _, block := range target.Body.Blocks {
		if block.Type == "image_optimizer_default_settings" {
			if settings != nil {
				t.Fatalf("image_optimizer_default_settings appears more than once:\n%s", main)
			}
			settings = block
		}
	}
	if settings == nil {
		t.Fatalf("image_optimizer_default_settings block missing:\n%s", main)
	}
	if settings.Body.Attributes["name"] != nil {
		t.Errorf("name was not removed:\n%s", main)
	}
	if got := hclStringAttr(t, settings, "resize_filter"); got != "lanczos3" {
		t.Errorf("resize_filter = %q, want lanczos3", got)
	}
	if !hclBoolAttr(t, settings, "webp") {
		t.Errorf("webp was not preserved:\n%s", main)
	}
	if !strings.Contains(main, "jpeg_quality  = var.jpeg_quality") {
		t.Errorf("jpeg_quality expression was not preserved:\n%s", main)
	}
}

func hclStringAttr(t *testing.T, block *hclsyntax.Block, name string) string {
	t.Helper()
	attr := block.Body.Attributes[name]
	if attr == nil {
		t.Fatalf("%s block has no %s", block.Type, name)
	}
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || value.Type() != cty.String {
		t.Fatalf("%s is not a static string: %s", name, diags)
	}
	return value.AsString()
}

func hclBoolAttr(t *testing.T, block *hclsyntax.Block, name string) bool {
	t.Helper()
	attr := block.Body.Attributes[name]
	if attr == nil {
		return false
	}
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || value.Type() != cty.Bool {
		t.Fatalf("%s is not a static bool: %s", name, diags)
	}
	return value.True()
}
