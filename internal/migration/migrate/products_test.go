package migrate

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

func TestSimpleProductMigrationRealServiceShape(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const input = `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 9.0"
    }
  }
}
provider "fastly" {}
resource "fastly_service_vcl" "demo_service" {
  name = "philipps-minimal-vcl-service"
  force_destroy = true
  domain {
    name = "www.philipps-minimal-vcl-service.com"
    comment = "Main public entrypoint"
  }
  backend {
    name = "origin-backend"
    address = "www.example.com"
    port = 443
  }
  product_enablement {
    domain_inspector = true
  }
}
`
	writeConfig(t, dir, "main.tf", input)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("plan blocked: issues=%#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	if len(plan.Changes) != 2 || len(plan.Moves) != 1 {
		t.Fatalf("wrong change/move counts: %#v", plan)
	}
	main := changedFile(t, plan, "main.tf")
	generated := changedFile(t, plan, "migration.tf")
	for _, expected := range []string{
		`resource "fastly_service_cdn_auto" "demo_service"`,
		`version = ">= 20.0.0"`,
		`name = "www.philipps-minimal-vcl-service.com"`,
		`address = "www.example.com"`,
	} {
		if !strings.Contains(main, expected) {
			t.Errorf("lost %q from main.tf:\n%s", expected, main)
		}
	}
	if strings.Contains(main, "product_enablement") {
		t.Fatalf("legacy product block remains:\n%s", main)
	}
	for _, expected := range []string{
		`resource "fastly_service_product_domain_inspector" "demo_service"`,
		`service_id = fastly_service_cdn_auto.demo_service.id`,
		`enabled    = true`,
		`import {`,
		`to = fastly_service_product_domain_inspector.demo_service`,
		`id = fastly_service_cdn_auto.demo_service.id`,
		`moved {`,
		`from = fastly_service_vcl.demo_service`,
		`to   = fastly_service_cdn_auto.demo_service`,
	} {
		if !strings.Contains(generated, expected) {
			t.Errorf("missing %q from migration.tf:\n%s", expected, generated)
		}
	}
	original, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil || string(original) != input {
		t.Fatalf("preview wrote input: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("preview wrote migration.tf: %v", err)
	}
}

func TestSimpleProductMultipleValuesAndIdempotency(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `provider "fastly" {
  alias = "edge"
}
resource "fastly_service_vcl" "demo" {
  provider = fastly.edge
  name = "demo"
  product_enablement {
    domain_inspector = true
    websockets = false
    origin_inspector = null
    brotli_compression = true
  }
}
`)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	generated := changedFile(t, plan, "migration.tf")
	if got := strings.Count(generated, "import {"); got != 3 {
		t.Errorf("imports = %d, want 3:\n%s", got, generated)
	}
	if got := strings.Count(generated, `resource "fastly_service_product_`); got != 3 {
		t.Errorf("product resources = %d, want 3:\n%s", got, generated)
	}
	if strings.Contains(generated, "origin_inspector") {
		t.Fatalf("null product was imported:\n%s", generated)
	}
	for _, expected := range []string{
		`resource "fastly_service_product_websockets" "demo"`,
		`enabled    = false`,
		`provider   = fastly.edge`,
		`id = fastly_service_cdn_auto.demo.id`,
	} {
		if !strings.Contains(generated, expected) {
			t.Errorf("missing %q:\n%s", expected, generated)
		}
	}
	for _, change := range plan.Changes {
		writeConfig(t, dir, change.Path, string(change.After))
	}
	rerun := newPlan(t, dir)
	if rerun.Blocked() || len(rerun.Changes) != 0 || len(rerun.Moves) != 0 {
		t.Fatalf("second run not idempotent: changes=%#v issues=%#v", rerun.Changes, rerun.Issues)
	}
}

func TestSimpleProductEmptyAndNullOnlyBlocks(t *testing.T) {
	t.Parallel()
	for _, content := range []string{
		"product_enablement {}",
		"product_enablement {\n domain_inspector = null\n}",
	} {
		t.Run(strings.ReplaceAll(content, "\n", "-"), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name = "demo"
  `+content+`
}
`)
			plan := newPlan(t, dir)
			if plan.Blocked() {
				t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
			}
			main := changedFile(t, plan, "main.tf")
			generated := changedFile(t, plan, "migration.tf")
			if strings.Contains(main, "product_enablement") {
				t.Fatalf("block remains:\n%s", main)
			}
			if strings.Contains(generated, "import {") || strings.Contains(generated, "fastly_service_product_") {
				t.Fatalf("empty/null product generated import:\n%s", generated)
			}
		})
	}
}

func TestSimpleProductLocalChildModule(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `module "edge" {
  source = "./modules/edge"
}
`)
	writeConfig(t, dir, "modules/edge/main.tf", `resource "fastly_service_vcl" "edge" {
  name = "edge"
  product_enablement {
    domain_inspector = true
  }
}
`)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	child := changedFile(t, plan, "modules/edge/migration.tf")
	root := changedFile(t, plan, "migration.tf")
	if strings.Contains(root, "required_version") {
		t.Fatalf("unexpected indexed-import requirement for a singleton:\n%s", root)
	}
	if !strings.Contains(root, "to = module.edge.fastly_service_product_domain_inspector.edge") ||
		!strings.Contains(root, "id = module.edge.fastly_migrate_fastly_service_cdn_auto_edge_id") ||
		!strings.Contains(child, "value = fastly_service_cdn_auto.edge.id") ||
		!strings.Contains(child, "service_id = fastly_service_cdn_auto.edge.id") ||
		!strings.Contains(child, "from = fastly_service_vcl.edge") || strings.Contains(child, "import {") {
		t.Fatalf("unexpected root/child product handoff:\n%s\n%s", root, child)
	}
	requireStableAfterApply(t, dir, plan)
}

func TestSimpleProductFailClosedWithoutPartialDiff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, extra, expected string }{
		{"unknown variable", `product_enablement { domain_inspector = var.enabled }`, "", "cannot be determined statically"},
		{"dynamic product enablement", `dynamic "product_enablement" {
  for_each = [1]
  content {
    domain_inspector = true
  }
}`, "", "Dynamic legacy service block"},
		{"literal plus dynamic product enablement", `product_enablement { domain_inspector = true }
dynamic "product_enablement" {
  for_each = [1]
  content {
    websockets = true
  }
}`, "", "Dynamic legacy service block"},
		{"invalid literal", `product_enablement { domain_inspector = "yes" }`, "", "must be a boolean or null"},
		{"comments would be discarded", `product_enablement {
 # Preserve this comment
 domain_inspector = true
}`, "", "comments"},
		{"duplicate aggregate blocks", `product_enablement { domain_inspector = true }
product_enablement { websockets = false }`, "", "multiple product_enablement blocks"},
		{
			"existing product collision", `product_enablement { domain_inspector = true }`,
			`resource "fastly_service_product_domain_inspector" "demo" {
  service_id = "existing"
}`, "already exists",
		},
		{
			"existing import collision", `product_enablement { domain_inspector = true }`,
			`import {
  to = fastly_service_product_domain_inspector.demo
  id = "another-service"
}`, "conflicts with the generated standalone product",
		},
		{"configurable product non-literal enabled", `product_enablement {
 bot_management {
  enabled = var.on
 }
}`, "", "product_enablement.bot_management.enabled must be a literal boolean"},
		{"configurable product non-literal setting", `product_enablement {
 ngwaf {
  enabled      = true
  workspace_id = var.workspace
 }
}`, "", "product_enablement.ngwaf.workspace_id must be a literal string"},
		{"configurable product unknown attribute", `product_enablement {
 ddos_protection {
  enabled = true
  level   = "high"
 }
}`, "", "product_enablement.ddos_protection.level is not supported"},
		{"configurable product duplicate block", `product_enablement {
 bot_management { enabled = true }
 bot_management { enabled = false }
}`, "", "multiple bot_management blocks"},
		{"bot_management missing contentguard", `product_enablement {
 bot_management { enabled = true }
}`, "", "product_enablement.bot_management.contentguard is required"},
		{"ddos_protection missing mode", `product_enablement {
 ddos_protection { enabled = true }
}`, "", "product_enablement.ddos_protection.mode is required"},
		{"ngwaf missing workspace_id", `product_enablement {
 ngwaf {
  enabled      = true
  traffic_ramp = 25
 }
}`, "", "product_enablement.ngwaf.workspace_id is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := `resource "fastly_service_vcl" "demo" {
  name = "demo"
` + tc.src + "\n}\n" + tc.extra
			writeConfig(t, dir, "main.tf", source)
			result := newPlan(t, dir)
			if !result.Blocked() || len(result.Changes) != 0 || len(result.Moves) != 0 {
				t.Fatalf("unsafe product split generated changes: %#v", result)
			}
			var messages []string
			for _, issue := range result.Issues {
				messages = append(messages, issue.Message)
			}
			for _, finding := range result.Analysis.Findings {
				messages = append(messages, finding.Message)
			}
			if !strings.Contains(strings.Join(messages, " "), tc.expected) {
				t.Fatalf("expected %q in issues/findings: %#v %#v", tc.expected, result.Issues, result.Analysis.Findings)
			}
			if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
				t.Fatalf("blocked migration wrote migration.tf: %v", err)
			}
			actual, err := os.ReadFile(filepath.Join(dir, "main.tf"))
			if err != nil || string(actual) != source {
				t.Fatalf("blocked migration altered configuration: %v", err)
			}
		})
	}
}

func TestSimpleProductRejectsRootImportOfChildProduct(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `module "edge" {
  source = "./modules/edge"
}

import {
  to = module.edge.fastly_service_product_domain_inspector.demo
  id = "existing"
}
`)
	writeConfig(t, dir, "modules/edge/main.tf", `resource "fastly_service_vcl" "demo" {
  name = "demo"
  product_enablement {
    domain_inspector = true
  }
}
`)
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("root import collision produced a partial migration: %#v", result)
	}
	var messages []string
	for _, issue := range result.Analysis.Findings {
		messages = append(messages, issue.Message)
	}
	if !strings.Contains(strings.Join(messages, " "), "generated standalone product fastly_service_product_domain_inspector.demo") {
		t.Fatalf("missing nested import collision diagnostic: %#v", result.Analysis.Findings)
	}
}

// Test the compiler guard directly as well as the analyzer-driven planner
// tests above. A dynamic aggregate must not escape the compiler if a caller
// ever supplies a preselected resource action.
func TestCompileSimpleProductsRejectsDynamicAggregate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, aggregate string
	}{
		{
			name: "dynamic only",
			aggregate: `dynamic "product_enablement" {
  for_each = [1]
  content {
    domain_inspector = true
  }
}`,
		},
		{
			name: "literal and dynamic",
			aggregate: `product_enablement { domain_inspector = true }
dynamic "product_enablement" {
  for_each = [1]
  content {
    websockets = false
  }
}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := `resource "fastly_service_vcl" "demo" {
  name = "demo"
` + tc.aggregate + `
}
`
			key := resourceKey{file: "main.tf", typ: "fastly_service_vcl", name: "demo"}
			index := moduleIndex{snapshots: map[string][]byte{"main.tf": []byte(source)}}
			edits, issues := compileSimpleProducts(key, nil, index)
			if len(edits) != 0 || len(issues) != 1 ||
				!strings.Contains(issues[0].Message, "dynamic product_enablement cannot be migrated safely") {
				t.Fatalf("dynamic aggregate was not blocked: edits=%#v issues=%#v", edits, issues)
			}
		})
	}
}

func TestConfigurableProductMigrationPreservesSettings(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_vcl" "demo" {
  name = "demo"
  product_enablement {
    websockets = true
    bot_management {
      enabled      = true
      contentguard = "on"
    }
    ddos_protection {
      enabled = true
      mode    = "block"
    }
    ngwaf {
      enabled      = true
      workspace_id = "ws-123"
      traffic_ramp = 25
    }
  }
}
`)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	main := changedFile(t, plan, "main.tf")
	if strings.Contains(main, "product_enablement") {
		t.Fatalf("legacy product block remains:\n%s", main)
	}
	generated := changedFile(t, plan, "migration.tf")
	if got := strings.Count(generated, "import {"); got != 4 {
		t.Errorf("imports = %d, want 4:\n%s", got, generated)
	}
	for _, expected := range []string{
		`resource "fastly_service_product_bot_management" "demo"`,
		`contentguard = "on"`,
		`resource "fastly_service_product_ddos_protection" "demo"`,
		`mode       = "block"`,
		`enabled    = true`,
		`resource "fastly_service_product_ngwaf" "demo"`,
		`workspace_id = "ws-123"`,
		`traffic_ramp = 25`,
		`to = fastly_service_product_ngwaf.demo`,
	} {
		if !strings.Contains(generated, expected) {
			t.Errorf("missing %q from migration.tf:\n%s", expected, generated)
		}
	}
}

func TestComputeProductSplitReferencesComputeAutoService(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `resource "fastly_service_compute" "demo" {
  name = "demo"
  product_enablement {
    websockets = true
  }
}
`)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	generated := changedFile(t, plan, "migration.tf")
	for _, expected := range []string{
		`service_id = fastly_service_compute_auto.demo.id`,
		`id = fastly_service_compute_auto.demo.id`,
	} {
		if !strings.Contains(generated, expected) {
			t.Errorf("missing %q:\n%s", expected, generated)
		}
	}
	if strings.Contains(generated, "fastly_service_cdn_auto") {
		t.Fatalf("Compute product references a CDN service:\n%s", generated)
	}
}

func TestProductImportInstanceKeys(t *testing.T) {
	for _, tc := range []struct{ meta, want string }{
		{"count = 2", "[count.index].id"}, {"for_each = toset([\"west\", \"east\"])", "[each.key].id"},
	} {
		dir := t.TempDir()
		writeConfig(t, dir, "main.tf", `module "one" { source="./shared" }
module "two" {
 source="./shared"
 count = 2
}`)
		writeConfig(t, dir, "shared/main.tf", `module "edge" {
 source="../service"
 for_each = { blue = 1 }
}`)
		writeConfig(t, dir, "service/main.tf", `resource "fastly_service_vcl" "shop" {
 `+tc.meta+`
 provider = fastly.edge
 product_enablement {
   domain_inspector = true
   bot_management {
     enabled = true
     contentguard = "on"
   }
 }
}`)
		p := newPlan(t, dir)
		if p.Blocked() {
			t.Fatalf("%v %v", p.Issues, p.Analysis.Findings)
		}
		root := changedFile(t, p, "migration.tf")
		if strings.Count(root, `required_version = ">= 1.8.0"`) != 1 {
			t.Fatalf("expected one root Terraform requirement:\n%s", root)
		}
		for _, address := range []string{
			`module.one.module.edge["blue"].fastly_service_product_domain_inspector.shop[`,
			`module.two[1].module.edge["blue"].fastly_service_product_bot_management.shop[`,
		} {
			if !strings.Contains(root, address) {
				t.Fatalf("missing %s:\n%s", address, root)
			}
		}
		leaf := changedFile(t, p, "service/migration.tf")
		if !strings.Contains(leaf, "fastly_service_cdn_auto.shop"+tc.want) || !strings.Contains(leaf, "fastly.edge") ||
			strings.Count(root, "import {") != 6 || strings.Count(leaf, "output ") != 1 {
			t.Fatal(leaf, root)
		}
		for _, report := range []func(io.Writer, Result) error{WriteText, WriteApplyPreview} {
			var output strings.Builder
			if err := report(&output, p); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"service/migration.tf", "shared/migration.tf"} {
				want := "WARNING shared local module (" + file + "): Product imports are generated only for this root."
				if strings.Count(output.String(), want) != 1 {
					t.Fatalf("expected one warning for %s:\n%s", file, &output)
				}
			}
		}
		requireStableAfterApply(t, dir, p)
	}
}

func TestProductImportRejectsReservedOutputAndIndexedHistory(t *testing.T) {
	for _, tc := range []struct{ root, child string }{
		{"", `output "fastly_migrate_fastly_service_cdn_auto_shop_id" { value="unrelated" }`},
		{`import {
 for_each = var.keys
 to = module.edge[each.key].fastly_service_product_domain_inspector.shop
 id = each.value
}`, ""},
	} {
		dir := t.TempDir()
		writeConfig(t, dir, "main.tf", `module "edge" {
 source="./service"
 for_each = {a=1}
}
`+tc.root)
		writeConfig(t, dir, "service/main.tf", `resource "fastly_service_vcl" "shop" {
 product_enablement { domain_inspector=true }
}
`+tc.child)
		before := readConfigFiles(t, dir)
		p := newPlan(t, dir)
		if !p.Blocked() || len(p.Changes) != 0 {
			t.Fatalf("expected collision: %v", p)
		}
		if _, err := p.Apply(t.Context(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
			t.Fatal("collision changed source")
		}
	}
}

func TestProductImportUnresolvedModuleKeysBlockWrite(t *testing.T) {
	for _, meta := range []string{"count = var.replicas", "for_each = var.regions", `for_each = toset([var.region])`, `for_each = toset([1, 2])`} {
		dir := t.TempDir()
		writeConfig(t, dir, "main.tf", "module \"edge\" {\n source = \"./edge\"\n "+meta+"\n}")
		writeConfig(t, dir, "edge/main.tf", `resource "fastly_service_compute" "demo" {
 product_enablement { websockets = true }
}`)
		before := readConfigFiles(t, dir)
		result := newPlan(t, dir)
		if !result.Blocked() || len(result.Changes) != 0 || !slices.ContainsFunc(result.Issues, func(i Issue) bool { return strings.Contains(i.Message, "module.edge offline") }) {
			t.Fatalf("expected module identity diagnostic: %v", result.Issues)
		}
		if _, err := result.Apply(t.Context(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
			t.Fatal("unresolved keys changed project")
		}
	}
}

func TestDisabledConfigurableProductsAreImportedAsDisabled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", `provider "fastly" {}
resource "fastly_service_vcl" "demo" {
  name = "demo"
  product_enablement {
    bot_management {
      enabled      = false
      contentguard = "on"
    }
    ddos_protection {
      enabled = false
      mode    = "block"
    }
    ngwaf {
      enabled      = false
      workspace_id = "ws-123"
      traffic_ramp = 25
    }
  }
}
`)
	plan := newPlan(t, dir)
	if plan.Blocked() {
		t.Fatalf("blocked: %#v findings=%#v", plan.Issues, plan.Analysis.Findings)
	}
	generated := changedFile(t, plan, "migration.tf")
	if got := strings.Count(generated, "import {"); got != 3 {
		t.Errorf("imports = %d, want 3:\n%s", got, generated)
	}
	for _, expected := range []string{
		`resource "fastly_service_product_bot_management" "demo"`,
		`contentguard = "on"`,
		`resource "fastly_service_product_ddos_protection" "demo"`,
		`mode       = "block"`,
		`resource "fastly_service_product_ngwaf" "demo"`,
		`workspace_id = "ws-123"`,
	} {
		if !strings.Contains(generated, expected) {
			t.Errorf("missing %q:\n%s", expected, generated)
		}
	}
	var report strings.Builder
	if err := WriteText(&report, plan); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bot_management", "ddos_protection", "ngwaf"} {
		if want := "WARNING fastly_service_product_" + name + ".demo (migration.tf)"; !strings.Contains(report.String(), want) {
			t.Errorf("report missing %q:\n%s", want, report.String())
		}
	}
	if !strings.Contains(report.String(), "first plan does not show enabled changing from true to false") {
		t.Errorf("report does not explain the check:\n%s", report.String())
	}
	if got := strings.Count(generated, "# Migrated from enabled = false."); got != 3 {
		t.Errorf("disabled warning comments = %d, want 3:\n%s", got, generated)
	}
	parsed, diags := hclsyntax.ParseConfig([]byte(generated), "migration.tf", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("generated HCL does not parse: %v\n%s", diags, generated)
	}
	disabled := map[string]bool{}
	for _, block := range parsed.Body.(*hclsyntax.Body).Blocks {
		if block.Type != "resource" || !strings.HasPrefix(block.Labels[0], "fastly_service_product_") {
			continue
		}
		attr := block.Body.Attributes["enabled"]
		if attr == nil {
			t.Errorf("%s has no enabled attribute:\n%s", block.Labels[0], generated)
			continue
		}
		value, vd := attr.Expr.Value(nil)
		if vd.HasErrors() || value.Type() != cty.Bool || value.True() {
			t.Errorf("%s enabled is not a literal false:\n%s", block.Labels[0], generated)
			continue
		}
		disabled[block.Labels[0]] = true
	}
	for _, name := range []string{"bot_management", "ddos_protection", "ngwaf"} {
		if !disabled["fastly_service_product_"+name] {
			t.Errorf("fastly_service_product_%s is not generated with enabled = false:\n%s", name, generated)
		}
	}
}

func TestDisabledConfigurableProductInChildModule(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const root = `module "edge" {
  source = "./modules/edge"
}
`
	const child = `resource "fastly_service_vcl" "edge" {
  name = "edge"
  product_enablement {
    bot_management {
      enabled      = false
      contentguard = "on"
    }
  }
}
`
	writeConfig(t, dir, "main.tf", root)
	writeConfig(t, dir, "modules/edge/main.tf", child)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %v, %v", result.Issues, result.Analysis.Findings)
	}
	rootHCL := changedFile(t, result, "migration.tf")
	childHCL := changedFile(t, result, "modules/edge/migration.tf")
	if !strings.Contains(rootHCL, "to = module.edge.fastly_service_product_bot_management.edge") ||
		!strings.Contains(rootHCL, "id = module.edge.fastly_migrate_fastly_service_cdn_auto_edge_id") ||
		strings.Contains(childHCL, "import {") || !strings.Contains(childHCL, "# Migrated from enabled = false.") {
		t.Fatalf("unexpected product handoff:\n%s\n%s", rootHCL, childHCL)
	}
	requireStableAfterApply(t, dir, result)
}

func TestProductMigrationGolden(t *testing.T) {
	t.Parallel()
	for _, family := range []string{"cdn", "compute"} {
		t.Run(family, func(t *testing.T) {
			t.Parallel()
			read := func(name string) string {
				data, err := os.ReadFile(filepath.Join("testdata", "products", family, name)) // #nosec G304 -- repository-owned fixtures
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			wantMain, wantMigration := read("expected.tf"), read("migration.tf")
			requireTargetSchemaShape(t, wantMain)
			requireTargetSchemaShape(t, wantMigration)
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", read("legacy.tf"))
			plan := newPlan(t, dir)
			if plan.Blocked() {
				t.Fatalf("plan blocked: issues=%v findings=%v", plan.Issues, plan.Analysis.Findings)
			}
			files := changedFiles(plan)
			if files["main.tf"] != wantMain {
				t.Errorf("main.tf golden mismatch:\n%s", files["main.tf"])
			}
			if files["migration.tf"] != wantMigration {
				t.Errorf("migration.tf golden mismatch:\n%s", files["migration.tf"])
			}
			requireStableAfterApply(t, dir, plan)
		})
	}
}
