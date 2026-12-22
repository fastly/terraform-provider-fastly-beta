package migrate

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

// A newly blocked or manual rule must have a fixture that actually reaches
// its diagnostic; an unrelated error in the same project cannot satisfy it.
func TestNonAutomaticCompatibilityRules(t *testing.T) {
	src, err := os.ReadFile("testdata/safety/blocked.tf")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeConfig(t, dir, "blocked.tf", string(src))
	writeConfig(t, dir, "eligible.tf", `resource "fastly_service_vcl" "eligible" { name = "eligible" }`)
	before := readConfigFiles(t, dir)
	result := newPlan(t, dir)
	var rendered strings.Builder
	if err := WriteText(&rendered, result); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	rules := map[string]compatibility.Rule{}
	for _, rule := range compatibility.Default().All() {
		rules[rule.ID] = rule
	}
	for _, f := range result.Analysis.Findings {
		if f.Severity != "error" || f.Range.Start.Line == 0 || f.Address == "" || f.Remediation == "" {
			continue
		}
		// The rendered diagnostic must locate the construct, name the rule
		// and carry the rule's remediation, not only populate the fields.
		file, err := filepath.Rel(result.Analysis.Root, f.Range.Filename)
		if err != nil {
			file = f.Range.Filename
		}
		header := fmt.Sprintf("  ERROR %s:%d:%d (%s) ", filepath.ToSlash(file), f.Range.Start.Line, f.Range.Start.Column, f.Address)
		if f.RuleID != "" {
			header += "[" + f.RuleID + "] "
		}
		header += f.Message + "\n"
		if !strings.Contains(rendered.String(), header+"    "+f.Remediation+"\n") {
			t.Errorf("diagnostic for %s is not rendered with its location and remediation", f.RuleID)
		}
		if rule, ok := rules[f.RuleID]; ok && rule.Notes != "" && !strings.Contains(f.Remediation, rule.Notes) {
			t.Errorf("diagnostic for %s does not carry the rule's remediation:\n got: %s\nwant: %s", f.RuleID, f.Remediation, rule.Notes)
		}
		found[f.RuleID] = true
	}
	for _, rule := range compatibility.Default().All() {
		if rule.Support == compatibility.SupportAutomatic {
			continue
		}
		id := rule.ID
		// These inventory entries describe whole groups of fields. Their
		// enclosing resource is rejected before individual fields are read.
		switch rule.Legacy {
		case "fastly_integration.<authentication fields>":
			id = "resource-integration"
		case "fastly_tls_private_key.<private key fields>":
			id = "resource-tls-private-key"
		}
		if !found[id] {
			t.Errorf("missing blocking diagnostic for %s (%s)", rule.ID, rule.Legacy)
		}
	}
	if !result.Blocked() || len(result.Changes) != 0 || len(result.Moves) != 0 {
		t.Fatal("expected no partial plan")
	}
	if _, err := result.Apply(t.Context(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
		t.Fatal("expected rejected write with original sources intact")
	}
}

func TestGeneratedProductStateAddressConflicts(t *testing.T) {
	const target = "fastly_service_product_domain_inspector.shop"
	for _, tc := range []struct {
		name, block string
		blocked     bool
	}{
		{"removed", "removed {\n from = " + target + "\n lifecycle { destroy = false }\n}", true},
		{"moved-to", "moved {\n from = fastly_service_product_domain_inspector.old\n to = " + target + "\n}", true},
		{"moved-from", "moved {\n from = " + target + "\n to = fastly_service_product_domain_inspector.other\n}", true},
		{"indexed import", "import {\n to = " + target + "[each.key]\n for_each = var.keys\n id = each.value\n}", true},
		{"unrelated", "removed {\n from = fastly_service_product_domain_inspector.other\n lifecycle { destroy = false }\n}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "service.tf", `resource "fastly_service_vcl" "shop" {
 name = "shop"
 product_enablement { domain_inspector = true }
}`)
			writeConfig(t, dir, "history.tf", tc.block)
			plan := newPlan(t, dir)
			if plan.Blocked() != tc.blocked {
				t.Fatalf("%v: %v", plan.Analysis.Findings, plan.Issues)
			}
			if tc.blocked {
				before := readConfigFiles(t, dir)
				if _, err := plan.Apply(t.Context(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
					t.Fatal("unsafe write")
				}
				var out strings.Builder
				if err := WriteText(&out, plan); err != nil || !strings.Contains(out.String(), target) || !strings.Contains(out.String(), "history.tf:") {
					t.Fatalf("%v: %s", err, &out)
				}
			}
		})
	}
}

func TestGeneratedProductClaimedByTwoServices(t *testing.T) {
	dir := t.TempDir()
	for _, service := range []string{"vcl", "compute"} {
		writeConfig(t, dir, service+".tf", fmt.Sprintf(`resource "fastly_service_%s" "shop" {
 name = "shop"
 product_enablement { domain_inspector = true }
}`, service))
	}
	p := newPlan(t, dir)
	var report strings.Builder
	if err := WriteText(&report, p); err != nil || !p.Blocked() || !strings.Contains(report.String(), "same target address") {
		t.Fatalf("%v: %s", err, &report)
	}
}

func TestGeneratedProductModuleScope(t *testing.T) {
	for _, scope := range []string{"first", "second"} {
		t.Run(scope, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", fmt.Sprintf(`module "first" { source = "./one" }
module "second" { source = "./two" }
import {
 to = module.%s.fastly_service_product_domain_inspector.shop
 id = "existing"
}`, scope))
			writeConfig(t, dir, "one/main.tf", `resource "fastly_service_vcl" "shop" {
 product_enablement { domain_inspector = true }
}`)
			writeConfig(t, dir, "two/main.tf", `resource "fastly_service_product_domain_inspector" "shop" { service_id = "other" }`)
			result := newPlan(t, dir)
			if result.Blocked() != (scope == "first") {
				t.Fatalf("%s: %v %v", scope, result.Analysis.Findings, result.Issues)
			}
		})
	}
}
