package analyze

import (
	"path/filepath"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

const legacyEntries = "fastly_compute_acl_entries"

// An earlier single-pass rewrite can leave historical removed blocks. Never
// treat a pre-existing removal as authorization to drop a live declaration.
func inspectACLRemoval(state *analysisState, file parsedFile, block *hclsyntax.Block) {
	from := block.Body.Attributes["from"]
	if from == nil {
		return
	}
	tr, diags := hcl.AbsTraversalForExpr(from.Expr)
	if diags.HasErrors() || len(tr) == 0 || tr.RootName() != legacyEntries {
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
		Message: "Review the existing Compute ACL entries removal. Expected a removed block in migration.tf with destroy = false.",
	})
}

// A forgotten collection has no target address. Any configuration reference to
// it (including depends_on, outputs, imports and moves) needs a user decision.
func checkACLForgets(state *analysisState) {
	if len(state.result.ACLForgets) == 0 {
		return
	}
	names := make(map[string]bool)
	for _, step := range state.result.ACLForgets {
		if names[step.Name] {
			state.result.Findings = append(state.result.Findings, Finding{
				Severity: SeverityError, Range: fileStartRange(filepath.Join(state.root, step.File)),
				Message: "Duplicate Compute ACL handoff for " + legacyEntries + "." + step.Name,
			})
		}
		names[step.Name] = true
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
						root = aclTraversalName(steps[0])
						steps = steps[1:]
					}
					if root != legacyEntries {
						continue
					}
					name := ""
					if len(steps) > 0 {
						name = aclTraversalName(steps[0])
					}
					if name == "" || names[name] {
						message := "Resolve this reference to " + legacyEntries + " before forgetting the collection. It has no target resource."
						from := block.Body.Attributes["from"]
						if block.Type == "removed" && from != nil && expr == from.Expr && name != "" {
							message = "A removed block already targets " + legacyEntries + "." + name +
								". Check Terraform state and resolve the conflicting resource and removed blocks before retrying."
						}
						state.result.Findings = append(state.result.Findings, Finding{
							Severity: SeverityError, Range: tr.SourceRange(),
							Message: message,
						})
					}
				}
			})
		}
	}
}

func aclTraversalName(step hcl.Traverser) string {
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
