package analyze

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"

	"github.com/fastly/go-fastly/v19/fastly"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

const dictionaryItems = "fastly_service_dictionary_items"

func dictionaryBinding(state *analysisState, b *hclsyntax.Block, serviceType string) (string, string) {
	return serviceCollectionBinding(state, b, serviceType, "dictionary", "dictionary_id")
}

func classifyDictionaryItems(state *analysisState, module string, b *hclsyntax.Block, managed bool) (*rewrite.CollectionForget, string) {
	if module != state.root || len(b.Body.Blocks) != 0 {
		return nil, "expected a root singleton dictionary items resource."
	}
	for k := range b.Body.Attributes {
		if !slices.Contains([]string{"service_id", "dictionary_id", "manage_items", "items"}, k) {
			return nil, "unsupported dictionary items attribute or meta-argument."
		}
	}
	svc, name := dictionaryBinding(state, b, "fastly_service_vcl")
	if svc == "" {
		return nil, "reference the legacy service ID directly and select dictionary_id by name from the same service."
	}
	parents, matches := 0, 0
	for _, file := range state.files {
		if file.moduleDir != module {
			continue
		}
		for _, other := range file.body.Blocks {
			if other.Type != "resource" || len(other.Labels) != 2 {
				continue
			}
			if other != b && other.Labels[0] == dictionaryItems && directServiceName(other, "fastly_service_cdn_auto") == svc {
				_, n := dictionaryBinding(state, other, "fastly_service_cdn_auto")
				if n == "" || n == name || strings.HasPrefix(name, "var.") || strings.HasPrefix(n, "var.") {
					return nil, "another dictionary collection may already own the target dictionary."
				}
			}
			if other.Labels[0] != "fastly_service_vcl" || other.Labels[1] != svc {
				continue
			}
			parents++
			for _, meta := range []string{"count", "for_each", "provider"} {
				if other.Body.Attributes[meta] != nil {
					return nil, "expected a singleton parent service using the default provider."
				}
			}
			for _, nested := range other.Body.Blocks {
				if nested.Type == "dynamic" && slices.Equal(nested.Labels, []string{"dictionary"}) {
					return nil, "dynamic dictionary blocks cannot establish unique ownership."
				}
				if nested.Type != "dictionary" {
					continue
				}
				attr := nested.Body.Attributes["name"]
				if attr == nil {
					return nil, "expected a named dictionary on the parent service."
				}
				key := serviceMemberSelector(state, attr.Expr)
				if key != name {
					if key == "" || strings.HasPrefix(key, "var.") || strings.HasPrefix(name, "var.") {
						return nil, "dictionary names on this service may overlap at apply time."
					}
					continue
				}
				matches++
				if attr := nested.Body.Attributes["write_only"]; attr != nil && managed {
					if v, ok := staticBool(attr.Expr); !ok || v {
						return nil, "managed dictionary items require a readable dictionary with write_only false or omitted."
					}
				}
			}
		}
	}
	if parents != 1 || matches != 1 {
		return nil, "expected exactly one matching dictionary on the referenced service."
	}
	if attr := b.Body.Attributes["items"]; managed && attr != nil && !collectionRootInput(state, attr.Expr) {
		if literal, ok := attr.Expr.(*hclsyntax.LiteralValueExpr); !ok || !literal.Val.IsNull() {
			if problem := dictionaryMapProblem(attr.Expr); problem != "" {
				return nil, problem
			}
		}
	}
	return claimCollection(state, b, "fastly_service_vcl."+svc+".dictionary["+name+"]", managed)
}

func dictionaryMapProblem(expr hclsyntax.Expression) string {
	v, d := expr.Value(nil)
	if d.HasErrors() || v.IsNull() || !v.IsWhollyKnown() || (!v.Type().IsMapType() && !v.Type().IsObjectType()) {
		return "items must be a literal string map or a declared root input."
	}
	if v.LengthInt() > fastly.MaximumDictionarySize {
		return "dictionary items exceed the supported item count."
	}
	for k, val := range v.AsValueMap() {
		text, err := convert.Convert(val, cty.String)
		if k == "" || utf8.RuneCountInString(k) > 256 || err != nil || text.IsNull() || utf8.RuneCountInString(text.AsString()) > 8000 {
			return "items must contain valid dictionary keys and string values within the provider limits."
		}
	}
	return ""
}
