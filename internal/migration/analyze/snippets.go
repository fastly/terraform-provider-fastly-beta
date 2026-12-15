package analyze

import (
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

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
		key := serviceMemberKey(id.Expr, "fastly_service_vcl", service, "dynamicsnippet", "snippet_id")
		var isStringKey bool
		selected, isStringKey, ok = rewrite.LiteralKey(key)
		ok = ok && isStringKey
	}
	return known && isString && ok && strings.TrimSpace(selected) != strings.TrimSpace(inline)
}

func attrIs(step hcl.Traverser, name string) bool {
	attr, ok := step.(hcl.TraverseAttr)
	return ok && attr.Name == name
}
