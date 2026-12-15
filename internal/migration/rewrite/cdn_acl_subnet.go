package rewrite

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"

	"github.com/fastly/terraform-provider-fastly-beta/internal/cdnacl"
	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

// CDNACLEntryIdentity validates the fields used by the target to identify an
// entry. The replacement is a Terraform number, or null for an omitted mask.
func CDNACLEntryIdentity(b *hclsyntax.Block) (key, replacement string, err error) {
	ip := b.Body.Attributes["ip"]
	if ip == nil {
		return "", "", fmt.Errorf("missing entry IP")
	}
	addr, d := ip.Expr.Value(nil)
	if d.HasErrors() || !addr.IsKnown() || addr.IsNull() || addr.Type() != cty.String {
		return "", "", fmt.Errorf("entry IP must be a known string")
	}
	mask := ""
	if a := b.Body.Attributes["subnet"]; a != nil {
		v, d := a.Expr.Value(nil)
		if d.HasErrors() || !v.IsKnown() {
			return "", "", fmt.Errorf("entry subnet must be known")
		}
		if !v.IsNull() {
			if v.Type() != cty.String && v.Type() != cty.Number {
				return "", "", fmt.Errorf("expected a decimal subnet")
			}
			s, err := convert.Convert(v, cty.String)
			if err != nil {
				return "", "", err
			}
			mask = s.AsString()
		}
	}
	n, present, err := legacystate.CDNACLSubnet(addr.AsString(), mask)
	if err != nil {
		return "", "", err
	}
	number := strconv.FormatInt(n, 10)
	replacement = "null"
	if present {
		replacement = number
	}
	return cdnacl.EntryKey(addr.AsString(), n), replacement, nil
}

// CDNACLEntryFields converts subnet expressions and the SDKv2 empty-comment
// sentinel. Preserve source bytes outside the edited expressions.
type CDNACLEntryFields struct{ File, Name string }

func (e CDNACLEntryFields) file() string    { return e.File }
func (e CDNACLEntryFields) canCreate() bool { return false }
func (e CDNACLEntryFields) apply(source []byte, filename string) ([]byte, error) {
	resource, err := requireResource(source, filename, "fastly_service_acl_entries", e.Name)
	if err != nil {
		return nil, err
	}
	var edits []replacement
	for _, entry := range resource.Body.Blocks {
		if entry.Type != "entry" {
			continue
		}
		if a := entry.Body.Attributes["subnet"]; a != nil {
			_, v, err := CDNACLEntryIdentity(entry)
			if err != nil {
				return nil, err
			}
			r := a.Expr.Range()
			edits = append(edits, replacement{start: r.Start.Byte, end: r.End.Byte, value: []byte(v)})
		}
		if a := entry.Body.Attributes["comment"]; a != nil {
			value, str, known := LiteralKey(a.Expr)
			if known && str && value == "" {
				r := a.Expr.Range()
				edits = append(edits, replacement{start: r.Start.Byte, end: r.End.Byte, value: []byte("null")})
			}
		}
	}
	if len(edits) == 0 {
		return source, nil
	}
	// A collection may contain ten thousand blocks. Copy each source span once.
	slices.SortFunc(edits, func(a, b replacement) int { return cmp.Compare(a.start, b.start) })
	var result bytes.Buffer
	last := 0
	for _, edit := range edits {
		result.Write(source[last:edit.start])
		result.Write(edit.value)
		last = edit.end
	}
	result.Write(source[last:])
	return result.Bytes(), nil
}
