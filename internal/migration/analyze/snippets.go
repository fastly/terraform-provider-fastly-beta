package analyze

import (
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// An inline dynamic snippet content expression makes CDN Auto a writer on
// subsequent service updates. A separate content resource must have exclusive
// ownership of its snippet, even with manage_snippets=false.
func checkSnippetOwnership(state *analysisState) {
	type owner struct {
		module string
		block  *hclsyntax.Block
	}
	var external []owner
	for _, file := range state.files {
		for _, b := range file.body.Blocks {
			if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == "fastly_service_dynamic_snippet_content" {
				external = append(external, owner{file.moduleDir, b})
			}
		}
	}
	if len(external) == 0 {
		return
	}
	for _, file := range state.files {
		for _, service := range file.body.Blocks {
			if service.Type != "resource" || len(service.Labels) != 2 || service.Labels[0] != "fastly_service_vcl" {
				continue
			}
			for _, snippet := range service.Body.Blocks {
				content := snippet.Body.Attributes["content"]
				if snippet.Type != "dynamicsnippet" || content == nil {
					continue
				}
				if v, ok := content.Expr.(*hclsyntax.LiteralValueExpr); ok && v.Val.IsNull() {
					continue
				}
				for _, other := range external {
					if distinctSnippetOwners(file.moduleDir == other.module, service.Labels[1], snippet, other.block) {
						continue
					}
					state.result.Findings = append(state.result.Findings, Finding{
						Severity:    SeverityError,
						RuleID:      "resource-service-dynamic-snippet-content",
						Range:       content.NameRange,
						Message:     "Dynamic snippet content may also be managed by a separate content resource.",
						Remediation: "Choose one content owner, or identify the separate snippet with a direct service ID and a name-to-snippet_id lookup.",
					})
					break
				}
			}
		}
	}
}

func distinctSnippetOwners(sameModule bool, service string, snippet, external *hclsyntax.Block) bool {
	id := external.Body.Attributes["service_id"]
	if id == nil {
		return false
	}
	tr, ds := hcl.AbsTraversalForExpr(id.Expr)
	if ds.HasErrors() || len(tr) != 3 || !attrIs(tr[2], "id") {
		return false
	}
	switch tr.RootName() {
	case "fastly_service_vcl", "fastly_service_cdn_auto", "fastly_service_cdn":
	default:
		return false
	}
	if !sameModule || tr.RootName() != "fastly_service_vcl" || !attrIs(tr[1], service) {
		return true
	}
	id = external.Body.Attributes["snippet_id"]
	name := snippet.Body.Attributes["name"]
	if id == nil || name == nil {
		return false
	}
	inline, isString, known := rewrite.LiteralKey(name.Expr)
	selected, ok := rewrite.FilteredSnippetOwner(external, service)
	if !ok {
		selected, ok = selectedSnippetName(id.Expr, service)
	}
	return known && isString && ok && strings.TrimSpace(selected) != strings.TrimSpace(inline)
}

// Recognize only a literal key in the documented name => snippet_id map.
func selectedSnippetName(expr hclsyntax.Expression, service string) (string, bool) {
	var collection, key hclsyntax.Expression
	switch e := expr.(type) {
	case *hclsyntax.RelativeTraversalExpr:
		if len(e.Traversal) != 1 {
			return "", false
		}
		index, ok := e.Traversal[0].(hcl.TraverseIndex)
		if !ok || index.Key.Type() != cty.String {
			return "", false
		}
		collection, key = e.Source, &hclsyntax.LiteralValueExpr{Val: index.Key}
	case *hclsyntax.IndexExpr:
		collection, key = e.Collection, e.Key
	case *hclsyntax.FunctionCallExpr:
		if e.Name != "lookup" || e.ExpandFinal || (len(e.Args) != 2 && len(e.Args) != 3) {
			return "", false
		}
		// A missing key with a null default cannot select another snippet.
		// Any other fallback might supply the inline snippet's ID.
		if len(e.Args) == 3 {
			fallback, ok := e.Args[2].(*hclsyntax.LiteralValueExpr)
			if !ok || !fallback.Val.IsNull() {
				return "", false
			}
		}
		collection, key = e.Args[0], e.Args[1]
	default:
		return "", false
	}
	loop, ok := collection.(*hclsyntax.ForExpr)
	if !ok || loop.KeyExpr == nil || loop.Group || loop.CondExpr != nil {
		return "", false
	}
	tr, ds := hcl.AbsTraversalForExpr(loop.CollExpr)
	if ds.HasErrors() || len(tr) != 3 || tr.RootName() != "fastly_service_vcl" ||
		!attrIs(tr[1], service) || !attrIs(tr[2], "dynamicsnippet") {
		return "", false
	}
	field := func(expr hclsyntax.Expression, name string) bool {
		t, ds := hcl.AbsTraversalForExpr(expr)
		return !ds.HasErrors() && len(t) == 2 && t.RootName() == loop.ValVar && attrIs(t[1], name)
	}
	name, isString, known := rewrite.LiteralKey(key)
	return name, known && isString && field(loop.KeyExpr, "name") && field(loop.ValExpr, "snippet_id")
}

func attrIs(step hcl.Traverser, name string) bool {
	attr, ok := step.(hcl.TraverseAttr)
	return ok && attr.Name == name
}
