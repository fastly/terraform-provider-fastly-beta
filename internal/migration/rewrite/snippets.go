package rewrite

import "github.com/hashicorp/hcl/v2/hclsyntax"

// The SDKv2 snippet content example iterates a name-keyed map of whole
// snippet objects but consumes only each.value.snippet_id. This projection
// preserves instance keys across the legacy set -> target list conversion.
func snippetContentProjection(b *hclsyntax.Block) *hclsyntax.ForExpr {
	if b.Type != "resource" || len(b.Labels) != 2 || b.Labels[0] != "fastly_service_dynamic_snippet_content" {
		return nil
	}
	each, id := b.Body.Attributes["for_each"], b.Body.Attributes["snippet_id"]
	if each == nil || id == nil {
		return nil
	}
	loop, ok := each.Expr.(*hclsyntax.ForExpr)
	if !ok || loop.KeyVar != "" || loop.Group || loop.KeyExpr == nil {
		return nil
	}
	pathIs := func(expr hclsyntax.Expression, root string, names ...string) bool {
		c, ok := expressionChain(expr, nil)
		if !ok || c.root != root || len(c.steps) != len(names) {
			return false
		}
		for i, name := range names {
			if c.steps[i].name != name {
				return false
			}
		}
		return true
	}
	if !pathIs(id.Expr, "each", "value", "snippet_id") || !pathIs(loop.KeyExpr, loop.ValVar, "name") ||
		!pathIs(loop.ValExpr, loop.ValVar) {
		return nil
	}
	if loop.CondExpr != nil {
		filter, ok := loop.CondExpr.(*hclsyntax.BinaryOpExpr)
		if !ok || filter.Op != hclsyntax.OpEqual || !pathIs(filter.LHS, loop.ValVar, "name") {
			return nil
		}
		if _, str, ok := LiteralKey(filter.RHS); !str || !ok {
			return nil
		}
	}
	// Other expressions must not expose the whole object or fields whose
	// defaults/ownership changed. Be conservative with nested blocks.
	if len(b.Body.Blocks) != 0 {
		return nil
	}
	for _, attr := range b.Body.Attributes {
		if attr == id || attr == each {
			continue
		}
		for _, c := range freeChains(attr.Expr) {
			if c.root == "each" && (len(c.steps) != 1 || c.steps[0].name != "key") {
				return nil
			}
		}
	}
	return loop
}

// FilteredSnippetOwner identifies a per-name external writer in the SDKv2
// for_each pattern. An unfiltered map can write every snippet in the service.
func FilteredSnippetOwner(b *hclsyntax.Block, service string) (string, bool) {
	loop := snippetContentProjection(b)
	if loop == nil || loop.CondExpr == nil {
		return "", false
	}
	c, ok := expressionChain(loop.CollExpr, nil)
	if !ok || c.root != "fastly_service_vcl" || len(c.steps) != 2 ||
		c.steps[0].name != service || c.steps[1].name != "dynamicsnippet" {
		return "", false
	}
	filter := loop.CondExpr.(*hclsyntax.BinaryOpExpr)
	name, _, literal := LiteralKey(filter.RHS)
	return name, literal
}
