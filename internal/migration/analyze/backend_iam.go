package analyze

import (
	"fmt"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// analyzeBackendIAM rejects legacy backend IAM settings that the target schema
// would reject. The legacy provider validated none of them. Unknown expressions
// are preserved for target-provider validation. Do not include IAM values in
// findings, even when they are statically known.
func analyzeBackendIAM(state *analysisState, block *hclsyntax.Block) {
	reject := func(rng hcl.Range, name, remediation string) {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityError, Range: rng,
			Message:     fmt.Sprintf("Legacy backend option %q cannot be safely migrated.", name),
			Remediation: remediation,
		})
	}
	attrs := block.Body.Attributes
	if attr := attrs["authentication"]; attr != nil {
		reject(attr.NameRange, "authentication",
			"Use the legacy flat iam_role and iam_external_id fields before migrating; mixed shapes cannot be verified.")
	}

	// configured reports an attribute that is not statically null. Unknown
	// expressions count as configured because we cannot prove they resolve to null.
	configured := func(name string) bool {
		attr := attrs[name]
		if attr == nil {
			return false
		}
		value, diags := attr.Expr.Value(nil)
		return diags.HasErrors() || !value.IsKnown() || !value.IsNull()
	}
	knownString := func(name string) (string, bool) {
		attr := attrs[name]
		if attr == nil {
			return "", false
		}
		value, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String {
			return "", false
		}
		return value.AsString(), true
	}

	fields := []string{"iam_vendor", "iam_product", "iam_region", "iam_role", "iam_external_id"}
	empty := make(map[string]bool, len(fields))
	for _, name := range fields {
		if value, ok := knownString(name); ok && value == "" {
			empty[name] = true
			reject(attrs[name].NameRange, name,
				"Remove the empty value; an empty string is the legacy default for an unset IAM field.")
		}
	}

	if value, ok := knownString("iam_vendor"); ok && value != "" && !slices.Contains([]string{"aws"}, value) {
		reject(attrs["iam_vendor"].NameRange, "iam_vendor",
			"Use a supported IAM vendor (aws) before migrating.")
	}
	if !configured("iam_vendor") {
		for _, name := range fields[1:] {
			if configured(name) && !empty[name] {
				reject(attrs[name].NameRange, name,
					"Set iam_vendor, or remove the IAM settings, before migrating; IAM settings without a vendor are not used.")
			}
		}
	}
	if configured("iam_external_id") && !empty["iam_external_id"] && !configured("iam_role") {
		reject(attrs["iam_external_id"].NameRange, "iam_external_id",
			"Set iam_role, or remove iam_external_id, before migrating; an external ID applies only to an IAM role.")
	}
}
