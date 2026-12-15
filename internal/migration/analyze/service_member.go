package analyze

import (
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// serviceMemberKey returns the selector of a name-to-ID projection on a service block.
func serviceMemberKey(expr hclsyntax.Expression, serviceType, service, block, id string) hclsyntax.Expression {
	var collection, key hclsyntax.Expression
	switch e := unwrapServiceExpr(expr).(type) {
	case *hclsyntax.RelativeTraversalExpr:
		if len(e.Traversal) != 1 {
			return nil
		}
		index, ok := e.Traversal[0].(hcl.TraverseIndex)
		if !ok || index.Key.Type() != cty.String {
			return nil
		}
		collection, key = e.Source, &hclsyntax.LiteralValueExpr{Val: index.Key}
	case *hclsyntax.IndexExpr:
		collection, key = e.Collection, e.Key
	case *hclsyntax.FunctionCallExpr:
		if e.Name != "lookup" || e.ExpandFinal || (len(e.Args) != 2 && len(e.Args) != 3) {
			return nil
		}
		// A missing key with a null default cannot select another member.
		// Any other fallback might supply another member's ID.
		if len(e.Args) == 3 {
			fallback, ok := e.Args[2].(*hclsyntax.LiteralValueExpr)
			if !ok || !fallback.Val.IsNull() {
				return nil
			}
		}
		collection, key = e.Args[0], e.Args[1]
	default:
		return nil
	}
	loop, ok := unwrapServiceExpr(collection).(*hclsyntax.ForExpr)
	if !ok || loop.KeyExpr == nil || loop.Group || loop.CondExpr != nil {
		return nil
	}
	tr, ds := hcl.AbsTraversalForExpr(loop.CollExpr)
	if ds.HasErrors() || len(tr) != 3 || tr.RootName() != serviceType ||
		!attrIs(tr[1], service) || !attrIs(tr[2], block) {
		return nil
	}
	field := func(expr hclsyntax.Expression, name string) bool {
		t, ds := hcl.AbsTraversalForExpr(expr)
		return !ds.HasErrors() && len(t) == 2 && t.RootName() == loop.ValVar && attrIs(t[1], name)
	}
	if !field(loop.KeyExpr, "name") || !field(loop.ValExpr, id) {
		return nil
	}
	return key
}

func unwrapServiceExpr(e hclsyntax.Expression) hclsyntax.Expression {
	for {
		p, ok := e.(*hclsyntax.ParenthesesExpr)
		if !ok {
			return e
		}
		e = p.Expression
	}
}
