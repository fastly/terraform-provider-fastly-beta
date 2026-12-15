package analyze

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

// cdnACLBinding recognizes a service and a name-keyed lookup in that same
// service's ACLs. Indexing the old set by position cannot establish identity.
func cdnACLBinding(state *analysisState, b *hclsyntax.Block, serviceType string) (service, acl string) {
	svc, id := b.Body.Attributes["service_id"], b.Body.Attributes["acl_id"]
	if svc == nil || id == nil {
		return "", ""
	}
	tr, d := hcl.AbsTraversalForExpr(svc.Expr)
	if d.HasErrors() || len(tr) != 3 || tr.RootName() != serviceType || !attrIs(tr[2], "id") {
		return "", ""
	}
	service = collectionTraversalName(tr[1])
	key := serviceMemberKey(id.Expr, serviceType, service, "acl", "acl_id")
	acl = aclSelector(state, key)
	if acl == "" {
		return "", ""
	}
	return service, acl
}

// Keep literal names and root input references distinct. Equality of the
// same input does not require reading a default, plan or Terraform state.
func aclSelector(state *analysisState, expr hclsyntax.Expression) string {
	if expr == nil {
		return ""
	}
	if v, str, ok := rewrite.LiteralKey(expr); ok && str && v != "" {
		return strconv.Quote(v)
	}
	if collectionRootInput(state, expr) {
		tr, _ := hcl.AbsTraversalForExpr(expr)
		return "var." + collectionTraversalName(tr[1])
	}
	return ""
}

func classifyCDNACLEntries(state *analysisState, module string, b *hclsyntax.Block, managed bool, wantAttrs int) (*rewrite.CollectionForget, string) {
	if module != state.root || len(b.Body.Attributes) != wantAttrs {
		return nil, "expected root singleton CDN ACL entries with service_id, acl_id and optional manage_entries."
	}
	svc, acl := cdnACLBinding(state, b, "fastly_service_vcl")
	if svc == "" || acl == "" {
		return nil, "reference the parent service ID directly and select its ACL by name, for example { for a in fastly_service_vcl.example.acl : a.name => a.acl_id }[\"office\"]."
	}
	matches := 0
	for _, file := range state.files {
		if file.moduleDir != module {
			continue
		}
		for _, other := range file.body.Blocks {
			if other.Type != "resource" || len(other.Labels) != 2 {
				continue
			}
			switch other.Labels[0] {
			case "fastly_service_cdn_acl_entries":
				if managed && other.Labels[1] == b.Labels[1] {
					return nil, "the target collection address is already occupied."
				}
				s, a := cdnACLBinding(state, other, "fastly_service_cdn_auto")
				if s == "" {
					s, a = cdnACLBinding(state, other, "fastly_service_vcl")
				}
				if s == "" || (s == svc && (a == acl || strings.HasPrefix(a, "var.") || strings.HasPrefix(acl, "var."))) {
					return nil, "cannot establish separate ownership for target collection " + other.Labels[1] + "."
				}
			case "fastly_service_vcl":
				if other.Labels[1] != svc {
					continue
				}
				for _, name := range []string{"count", "for_each", "provider"} {
					if other.Body.Attributes[name] != nil {
						return nil, "expected a singleton parent service using the default provider."
					}
				}
				aclCount := 0
				for _, nested := range other.Body.Blocks {
					if nested.Type != "acl" {
						continue
					}
					aclCount++
					if name := nested.Body.Attributes["name"]; name != nil && aclSelector(state, name.Expr) == acl {
						matches++
					}
				}
				if strings.HasPrefix(acl, "var.") && aclCount != 1 {
					return nil, "a variable ACL name requires a single ACL on the parent service."
				}
			}
		}
	}
	if matches != 1 {
		return nil, "the named ACL must be declared exactly once in the referenced service."
	}
	seen := map[string]bool{}

	for _, e := range b.Body.Blocks {
		if e.Type != "entry" || len(e.Labels) != 0 || len(e.Body.Blocks) != 0 {
			return nil, "only literal CDN ACL entry blocks are supported."
		}
		for _, name := range slices.Sorted(maps.Keys(e.Body.Attributes)) {
			if !slices.Contains([]string{"ip", "subnet", "comment", "negated"}, name) {
				return nil, "unexpected entry attribute " + name + "."
			}
		}
		if !managed {
			continue
		}
		key, _, err := rewrite.CDNACLEntryIdentity(e)
		if err != nil {
			return nil, err.Error()
		}
		if seen[key] {
			return nil, "duplicate IP and subnet within the managed ACL."
		}
		seen[key] = true
	}
	return claimCollection(state, b, fmt.Sprintf("fastly_service_vcl.%s.acl[%s]", svc, acl), managed)
}
