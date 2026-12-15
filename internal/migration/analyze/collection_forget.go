package analyze

import (
	"path/filepath"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

type collectionFamily struct {
	parent, targetParent, parentID, targetID, target, noun, members string
}

var collectionFamilies = map[string]collectionFamily{
	"fastly_compute_acl_entries": {
		parent: "fastly_compute_acl", targetParent: "fastly_acl", target: "fastly_acl_entries",
		parentID: "compute_acl_id", targetID: "acl_id", noun: "ACL", members: "prefixes",
	},
	"fastly_service_acl_entries":      {parent: "fastly_service_vcl", targetParent: "fastly_service_cdn_auto", target: "fastly_service_cdn_acl_entries", noun: "CDN ACL", members: "entries"},
	"fastly_service_dictionary_items": {parent: "fastly_service_vcl", targetParent: "fastly_service_cdn_auto", target: "fastly_service_dictionary_items", noun: "dictionary", members: "keys"},
	"fastly_configstore_entries": {
		parent: "fastly_configstore", targetParent: "fastly_configstore", target: "fastly_configstore_items",
		parentID: "store_id", targetID: "store_id", noun: "Config Store", members: "keys",
	},
}

// An earlier single-pass rewrite can leave historical removed blocks. Never
// treat a pre-existing removal as authorization to drop a live declaration.
func inspectCollectionRemoval(state *analysisState, file parsedFile, block *hclsyntax.Block) {
	from := block.Body.Attributes["from"]
	if from == nil {
		return
	}
	tr, diags := hcl.AbsTraversalForExpr(from.Expr)
	if diags.HasErrors() || len(tr) == 0 {
		return
	}
	if _, ok := collectionFamilies[tr.RootName()]; !ok {
		return
	}
	if file.moduleDir == state.root && filepath.Base(block.TypeRange.Filename) == "migration.tf" &&
		len(tr) == 2 && len(block.Body.Attributes) == 1 && len(block.Body.Blocks) == 1 {
		life := block.Body.Blocks[0]
		if attr := life.Body.Attributes["destroy"]; attr != nil && life.Type == "lifecycle" &&
			len(life.Body.Attributes) == 1 && len(life.Body.Blocks) == 0 {
			if destroy, known := staticBool(attr.Expr); known && !destroy {
				return
			}
		}
	}
	state.result.Findings = append(state.result.Findings, Finding{
		Severity: SeverityError, Range: block.TypeRange,
		Message: "Review the existing " + tr.RootName() + " removal. Expected a removed block in migration.tf with destroy = false.",
	})
}

// A forgotten collection has no target address. Any configuration reference to
// it (including depends_on, outputs, imports and moves) needs a user decision.
func checkCollectionForgets(state *analysisState) {
	if len(state.collectionOwners) == 0 {
		return
	}
	owners := make(map[string]bool, len(state.collectionOwners))
	for _, address := range state.collectionOwners {
		owners[address] = true
	}
	names := make(map[string]bool)
	for _, step := range state.result.CollectionForgets {
		if names[step.Address()] {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError, Range: fileStartRange(filepath.Join(state.root, step.File)),
				Message: "Duplicate collection handoff for " + step.Address(),
			})
		}
		names[step.Address()] = true
	}
	for _, file := range state.files {
		if file.moduleDir != state.root {
			continue
		}
		for _, block := range file.body.Blocks {
			walkExpressions(block.Body, func(expr hclsyntax.Expression) {
				for _, tr := range expr.Variables() {
					if len(tr) == 0 {
						continue
					}
					root := tr.RootName()
					steps := tr[1:]
					if root == "resource" && len(steps) > 0 {
						root = collectionTraversalName(steps[0])
						steps = steps[1:]
					}
					if _, ok := collectionFamilies[root]; !ok {
						continue
					}
					name := ""
					if len(steps) > 0 {
						name = collectionTraversalName(steps[0])
					}
					address := root + "." + name
					from := block.Body.Attributes["from"]
					var message string
					switch {
					case block.Type == "removed" && from != nil && expr == from.Expr && owners[address]:
						message = "A removed block already targets " + address +
							". Check Terraform state and resolve the conflicting resource and removed blocks before retrying."
					case names[address] || (name == "" && len(names) != 0):
						message = "Resolve this reference to " + root + " before forgetting the collection. It has no target resource."
					default:
						continue
					}
					state.result.Findings = append(state.result.Findings, Finding{
						Severity: SeverityError, Range: tr.SourceRange(), Message: message,
					})
				}
			})
		}
	}
}

func collectionTraversalName(step hcl.Traverser) string {
	switch s := step.(type) {
	case hcl.TraverseAttr:
		return s.Name
	case hcl.TraverseIndex:
		if s.Key.IsKnown() && !s.Key.IsNull() && s.Key.Type() == cty.String {
			return s.Key.AsString()
		}
	}
	return ""
}
