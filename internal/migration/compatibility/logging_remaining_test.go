package compatibility

import (
	"strings"
	"testing"
)

// The VCL-07 credential routes were already registered in attributeRules.
// Reuse those rules rather than appending duplicate source routes.
func TestRemainingCDNLoggingRoutesUseExistingRegistryRules(t *testing.T) {
	t.Parallel()

	registry, err := NewRegistry(allRules())
	if err != nil {
		t.Fatalf("built-in migration registry is invalid: %v", err)
	}

	checked := 0
	for block, fields := range RemainingCDNLoggingFields {
		for _, field := range fields {
			object, member, nested := RemainingCDNLoggingObjectRoute(block, field)
			if !nested {
				continue
			}
			legacy := "fastly_service_vcl." + block + "." + field
			want := "fastly_service_cdn_auto." + block + "." + object + "." + member
			var matches []Rule
			for _, rule := range registry.RulesForLegacy(legacy) {
				if rule.Kind == ConstructAttribute && rule.Family == FamilyCDN {
					matches = append(matches, rule)
				}
			}
			if len(matches) != 1 {
				t.Errorf("%s: expected exactly one CDN credential route, got %d", legacy, len(matches))
				continue
			}
			rule := matches[0]
			if rule.Target != want || rule.Support != SupportAutomatic ||
				rule.HCL != HCLReshape || rule.State != StateMove {
				t.Errorf("%s: unexpected credential mapping: %+v; want %s", legacy, rule, want)
			}
			checked++
		}
	}
	if checked != 14 {
		t.Errorf("expected 14 existing credential routes, checked %d", checked)
	}
}

// Every enabled Compute endpoint must move automatically, and every
// credential field must have exactly one reviewed Compute route.
func TestRemainingComputeLoggingBlocksAreAutomatic(t *testing.T) {
	t.Parallel()

	registry := Default()
	enabled, routes := 0, 0
	for block, fields := range RemainingCDNLoggingFields {
		if !IsRemainingComputeLoggingBlock(block) {
			continue
		}
		enabled++
		legacy := "fastly_service_compute." + block
		var blockRules []Rule
		for _, rule := range registry.RulesForLegacy(legacy) {
			if rule.Kind == ConstructServiceBlock && rule.Family == FamilyCompute {
				blockRules = append(blockRules, rule)
			}
		}
		if len(blockRules) != 1 {
			t.Errorf("%s: expected one Compute block rule, got %d", legacy, len(blockRules))
			continue
		}
		rule := blockRules[0]
		if rule.Target != "fastly_service_compute_auto."+block || rule.Support != SupportAutomatic ||
			rule.State != StateMove || strings.TrimSpace(rule.ProviderPrerequisite) != "" {
			t.Errorf("%s: unexpected Compute block rule %+v", legacy, rule)
		}
		for _, field := range fields {
			object, member, nested := RemainingCDNLoggingObjectRoute(block, field)
			if !nested {
				continue
			}
			want := "fastly_service_compute_auto." + block + "." + object + "." + member
			var matches []Rule
			for _, attr := range registry.RulesForLegacy(legacy + "." + field) {
				if attr.Kind == ConstructAttribute && attr.Family == FamilyCompute {
					matches = append(matches, attr)
				}
			}
			if len(matches) != 1 || matches[0].Target != want || matches[0].Support != SupportAutomatic ||
				matches[0].HCL != HCLReshape || matches[0].State != StateMove {
				t.Errorf("%s.%s: expected one Compute credential route to %s, got %+v", legacy, field, want, matches)
				continue
			}
			routes++
		}
		wantHCL := HCLReshape
		if len(credentialFields(block)) == 0 {
			wantHCL = HCLUnchanged
		}
		if rule.HCL != wantHCL {
			t.Errorf("%s: HCL strategy = %s, want %s", legacy, rule.HCL, wantHCL)
		}
	}
	if enabled != 12 || routes != 14 {
		t.Errorf("expected 12 enabled Compute endpoints and 14 credential routes, got %d and %d", enabled, routes)
	}
}

func credentialFields(block string) []string {
	var out []string
	for _, field := range RemainingCDNLoggingFields[block] {
		if _, _, nested := RemainingCDNLoggingObjectRoute(block, field); nested {
			out = append(out, field)
		}
	}
	return out
}

func TestRemainingComputeLoggingLegacyFieldRejectsVCLOnlyFields(t *testing.T) {
	t.Parallel()

	for _, field := range []string{"format", "format_version", "placement", "response_condition"} {
		if RemainingComputeLoggingLegacyField("logging_datadog", field) {
			t.Errorf("Compute Datadog accepted VCL-only field %s", field)
		}
		if !RemainingComputeLoggingLegacyField("logging_newrelicotlp", field) {
			t.Errorf("Compute New Relic OTLP rejected published field %s", field)
		}
	}
	if !RemainingComputeLoggingLegacyField("logging_datadog", "token") {
		t.Error("Compute Datadog rejected token")
	}
}

// Defaults are HCL reshapes, even if the endpoint has no nested credentials.
// Marking these blocks HCLUnchanged prevents the analyzer from scheduling
// their format/message_type edits.
func TestRemainingLoggingDefaultPinningIsScheduled(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		legacy, target string
	}{
		{"fastly_service_vcl.logging_papertrail", "fastly_service_cdn_auto.logging_papertrail"},
		{"fastly_service_vcl.logging_sumologic", "fastly_service_cdn_auto.logging_sumologic"},
		{"fastly_service_compute.logging_sumologic", "fastly_service_compute_auto.logging_sumologic"},
	} {
		t.Run(tc.legacy, func(t *testing.T) {
			var matches []Rule
			for _, rule := range Default().RulesForLegacy(tc.legacy) {
				if rule.Kind == ConstructServiceBlock {
					matches = append(matches, rule)
				}
			}
			if len(matches) != 1 {
				t.Fatalf("%s: expected one block rule, found %d", tc.legacy, len(matches))
			}
			rule := matches[0]
			if rule.Target != tc.target || rule.Support != SupportAutomatic ||
				rule.HCL != HCLReshape || rule.State != StateMove {
				t.Fatalf("%s: default pinning cannot run with rule %+v", tc.legacy, rule)
			}
		})
	}
}
