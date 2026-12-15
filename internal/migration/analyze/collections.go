package analyze

import (
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// classifyCollection selects a rewrite from configuration alone. A variable
// default cannot decide whether to discard a resource in every workspace.
func classifyCollection(state *analysisState, moduleDir string, b *hclsyntax.Block, family collectionFamily) (*rewrite.CollectionForget, string) {
	managed := false // SDKv2 default
	wantAttrs := 2
	flagName := "manage_entries"
	if b.Labels[0] == dictionaryItems {
		flagName = "manage_items"
	}
	if flag := b.Body.Attributes[flagName]; flag != nil {
		wantAttrs++
		var known bool
		managed, known = staticBool(flag.Expr)
		if !known || len(flag.Expr.Variables()) != 0 {
			return nil, flagName + " cannot be resolved offline. Verify ownership in each workspace before using a constant true or false. Do not infer ownership from a variable default."
		}
	}
	if b.Labels[0] == dictionaryItems {
		return classifyDictionaryItems(state, moduleDir, b, managed)
	}
	if b.Labels[0] == "fastly_service_acl_entries" {
		return classifyCDNACLEntries(state, moduleDir, b, managed, wantAttrs)
	}
	parentAttr, entries := b.Body.Attributes[family.parentID], b.Body.Attributes["entries"]
	if moduleDir != state.root || len(b.Body.Blocks) != 0 || len(b.Body.Attributes) != wantAttrs || parentAttr == nil || entries == nil {
		return nil, "expected a root-module collection with only " + family.parentID + ", entries and optional manage_entries."
	}
	tr, d := hcl.AbsTraversalForExpr(parentAttr.Expr)
	if d.HasErrors() || len(tr) != 3 || tr.RootName() != family.parent {
		return nil, family.parentID + " must directly reference a root " + family.parent + " resource."
	}
	label, named := tr[1].(hcl.TraverseAttr)
	last, field := tr[2].(hcl.TraverseAttr)
	if !named || !field || last.Name != "id" {
		return nil, family.parentID + " must directly reference the parent resource's id."
	}
	if problem := checkCollectionParent(state, family, label.Name, b.Labels[1], managed); problem != "" {
		return nil, problem
	}
	if step, problem := claimCollection(state, b, family.parent+"."+label.Name, managed); step != nil || problem != "" {
		return step, problem
	}

	// Preserve a declared root input unchanged. The provider compares the
	// resolved map with the moved state when the user runs Terraform.
	if collectionRootInput(state, entries.Expr) {
		return nil, ""
	}
	v, diags := entries.Expr.Value(nil)
	if diags.HasErrors() || !v.IsWhollyKnown() || v.IsNull() || (!v.Type().IsObjectType() && !v.Type().IsMapType()) {
		return nil, "managed entries must be a literal map or a declared root input."
	}
	for key, value := range v.AsValueMap() {
		if family.parent == "fastly_configstore" {
			if key == "" || utf8.RuneCountInString(key) > 256 || value.IsNull() || value.Type() != cty.String || utf8.RuneCountInString(value.AsString()) > 8000 {
				return nil, "Config Store entries require nonempty keys of at most 256 characters and string values of at most 8000 characters."
			}
			continue
		}
		prefix, err := netip.ParsePrefix(key)
		if err != nil || prefix.Masked().String() != key || value.IsNull() || value.Type() != cty.String ||
			(value.AsString() != "ALLOW" && value.AsString() != "BLOCK") {
			return nil, "managed entries require canonical CIDR prefixes and ALLOW or BLOCK actions."
		}
	}
	return nil, ""
}

func collectionRootInput(state *analysisState, expr hclsyntax.Expression) bool {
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

func checkCollectionParent(state *analysisState, family collectionFamily, name, collection string, managed bool) string {
	address := family.parent + "." + name
	var parent *hclsyntax.Block
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, b := range file.body.Blocks {
			if b.Type != "resource" || len(b.Labels) != 2 {
				continue
			}
			if b.Labels[0] == family.target {
				target := family.target + "." + b.Labels[1]
				// A forget has no target address. A move keeps the collection
				// label, which can differ from the parent label.
				if managed && b.Labels[1] == collection {
					return "the target address " + target + " is already occupied."
				}
				other := existingCollectionParent(family, b)
				if other == "" {
					return "cannot verify that " + target + " belongs to a different " + family.noun + ". Check its " + family.targetID + " reference."
				}
				if other == name {
					return target + " already references the " + family.noun + " being migrated (" + address + ")."
				}
			}
			if b.Labels[0] == family.parent && b.Labels[1] == name {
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
		if family.parent == "fastly_configstore" && key == "force_destroy" {
			// The parent attribute rule accepts only a statically disabled policy.
			continue
		}
		if key != "name" {
			return "parent " + address + " has an unsupported attribute " + key + ". Only name is supported when migrating its entries."
		}
	}
	attr := parent.Body.Attributes["name"]
	if attr == nil {
		return "parent " + address + " is missing its required name attribute."
	}
	if v, ok := staticString(attr.Expr); (!ok || strings.TrimSpace(v) == "") && !collectionRootInput(state, attr.Expr) {
		return "the name of " + address + " must be a nonempty literal or a declared root input."
	}
	return ""
}

// A direct reference to another parent establishes a separate HCL owner.
// An opaque ID or alias cannot establish that distinction offline.
func existingCollectionParent(family collectionFamily, block *hclsyntax.Block) string {
	attr := block.Body.Attributes[family.targetID]
	if attr == nil {
		return ""
	}
	tr, diags := hcl.AbsTraversalForExpr(attr.Expr)
	if diags.HasErrors() || len(tr) == 0 {
		return ""
	}
	typ, steps := tr.RootName(), tr[1:]
	if typ == "resource" && len(steps) > 0 {
		typ, steps = collectionTraversalName(steps[0]), steps[1:]
	}
	if (typ != family.targetParent && typ != family.parent) || len(steps) != 2 || collectionTraversalName(steps[1]) != "id" {
		return ""
	}
	return collectionTraversalName(steps[0])
}

// claimCollection ensures that each underlying container has one collection owner.
func claimCollection(state *analysisState, b *hclsyntax.Block, parentAddress string, managed bool) (*rewrite.CollectionForget, string) {
	if state.collectionOwners == nil {
		state.collectionOwners = make(map[string]string)
	}
	if other := state.collectionOwners[parentAddress]; other != "" {
		return nil, "another collection " + other + " already references " + parentAddress + ". Resolve ownership before migration."
	}
	state.collectionOwners[parentAddress] = b.Labels[0] + "." + b.Labels[1]
	if !managed {
		return &rewrite.CollectionForget{File: filepath.Base(b.TypeRange.Filename), Type: b.Labels[0], Name: b.Labels[1]}, ""
	}

	return nil, ""
}
