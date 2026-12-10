package analyze

import (
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// classifyComputeACL selects a rewrite from configuration alone. A variable
// default cannot decide whether to discard a resource in every workspace.
func classifyComputeACL(state *analysisState, moduleDir string, b *hclsyntax.Block) (*rewrite.ACLForget, string) {
	managed := false // SDKv2 default
	wantAttrs := 2
	if flag := b.Body.Attributes["manage_entries"]; flag != nil {
		wantAttrs++
		var known bool
		managed, known = staticBool(flag.Expr)
		if !known || len(flag.Expr.Variables()) != 0 {
			return nil, "manage_entries cannot be resolved offline. Verify ownership in each workspace before using a constant true or false. Do not infer ownership from a variable default."
		}
	}
	parentAttr, entries := b.Body.Attributes["compute_acl_id"], b.Body.Attributes["entries"]
	if moduleDir != state.root || len(b.Body.Blocks) != 0 || len(b.Body.Attributes) != wantAttrs || parentAttr == nil || entries == nil {
		return nil, "expected a root-module collection with only compute_acl_id, entries and optional manage_entries."
	}
	tr, d := hcl.AbsTraversalForExpr(parentAttr.Expr)
	if d.HasErrors() || len(tr) != 3 || tr.RootName() != "fastly_compute_acl" {
		return nil, "compute_acl_id must directly reference a root Compute ACL."
	}
	label, named := tr[1].(hcl.TraverseAttr)
	last, field := tr[2].(hcl.TraverseAttr)
	if !named || !field || last.Name != "id" {
		return nil, "compute_acl_id must directly reference a migrated Compute ACL's id."
	}
	if problem := checkACLParent(state, label.Name, b.Labels[1], managed); problem != "" {
		return nil, problem
	}
	if state.aclOwners == nil {
		state.aclOwners = make(map[string]string)
	}
	if other := state.aclOwners[label.Name]; other != "" {
		return nil, "another collection " + other + " already references fastly_compute_acl." + label.Name + ". Resolve ownership before migration."
	}
	state.aclOwners[label.Name] = legacyEntries + "." + b.Labels[1]
	if !managed {
		return &rewrite.ACLForget{File: filepath.Base(b.TypeRange.Filename), Name: b.Labels[1]}, ""
	}

	// Preserve a declared root input unchanged. The provider compares the
	// resolved map with the moved state when the user runs Terraform.
	if aclRootInput(state, entries.Expr) {
		return nil, ""
	}
	v, diags := entries.Expr.Value(nil)
	if diags.HasErrors() || !v.IsWhollyKnown() || v.IsNull() || (!v.Type().IsObjectType() && !v.Type().IsMapType()) {
		return nil, "managed entries must be a literal map or a declared root input."
	}
	for key, action := range v.AsValueMap() {
		prefix, err := netip.ParsePrefix(key)
		if err != nil || prefix.Masked().String() != key || action.IsNull() || action.Type() != cty.String ||
			(action.AsString() != "ALLOW" && action.AsString() != "BLOCK") {
			return nil, "managed entries require canonical CIDR prefixes and ALLOW or BLOCK actions."
		}
	}
	return nil, ""
}

func aclRootInput(state *analysisState, expr hclsyntax.Expression) bool {
	tr, diags := hcl.AbsTraversalForExpr(expr)
	if diags.HasErrors() || len(tr) != 2 || tr.RootName() != "var" {
		return false
	}
	step, ok := tr[1].(hcl.TraverseAttr)
	if !ok {
		return false
	}
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, block := range file.body.Blocks {
			if block.Type == "variable" && slices.Equal(block.Labels, []string{step.Name}) {
				return true
			}
		}
	}
	return false
}

func checkACLParent(state *analysisState, name, collection string, managed bool) string {
	address := "fastly_compute_acl." + name
	var parent *hclsyntax.Block
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, b := range file.body.Blocks {
			if b.Type != "resource" || len(b.Labels) != 2 {
				continue
			}
			if b.Labels[0] == "fastly_acl_entries" {
				target := "fastly_acl_entries." + b.Labels[1]
				// A forget has no target address. A move keeps the collection
				// label, which can differ from the parent ACL label.
				if managed && b.Labels[1] == collection {
					return "the target address " + target + " is already occupied."
				}
				other := existingACLParent(b)
				if other == "" {
					return "cannot verify that " + target + " belongs to a different ACL. Check its acl_id reference."
				}
				if other == name {
					return target + " already references the ACL being migrated (" + address + ")."
				}
			}
			if b.Labels[0] == "fastly_compute_acl" && b.Labels[1] == name {
				if parent != nil {
					return "duplicate parent " + address + "."
				}
				parent = b
			}
		}
	}
	if parent == nil {
		return "parent " + address + " is missing from the root module."
	}
	if len(parent.Body.Blocks) > 0 {
		return "parent " + address + " has an unsupported " + parent.Body.Blocks[0].Type + " block. Only name is supported when migrating its entries."
	}
	for _, key := range slices.Sorted(maps.Keys(parent.Body.Attributes)) {
		if key != "name" {
			return "parent " + address + " has an unsupported attribute " + key + ". Only name is supported when migrating its entries."
		}
	}
	attr := parent.Body.Attributes["name"]
	if attr == nil {
		return "parent " + address + " is missing its required name attribute."
	}
	if v, ok := staticString(attr.Expr); (!ok || strings.TrimSpace(v) == "") && !aclRootInput(state, attr.Expr) {
		return "the name of " + address + " must be a nonempty literal or a declared root input."
	}
	return ""
}

// A direct reference to another ACL establishes a separate HCL owner.
// An opaque ID or alias cannot establish that distinction offline.
func existingACLParent(block *hclsyntax.Block) string {
	attr := block.Body.Attributes["acl_id"]
	if attr == nil {
		return ""
	}
	tr, diags := hcl.AbsTraversalForExpr(attr.Expr)
	if diags.HasErrors() || len(tr) == 0 {
		return ""
	}
	typ, steps := tr.RootName(), tr[1:]
	if typ == "resource" && len(steps) > 0 {
		typ, steps = aclTraversalName(steps[0]), steps[1:]
	}
	if (typ != "fastly_acl" && typ != "fastly_compute_acl") || len(steps) != 2 || aclTraversalName(steps[1]) != "id" {
		return ""
	}
	return aclTraversalName(steps[0])
}
