// Package aclstudy generates a target configuration for the isolated Compute ACL ownership experiment.
package aclstudy

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

var aclIDPattern = regexp.MustCompile("^[A-Za-z0-9]+$")

// Generate accepts the two literal fixture resources only. It preserves the fixture's Terraform
// labels and derives the import scope from its configured prefixes.
func Generate(source []byte, aclID string) ([]byte, error) {
	if !aclIDPattern.MatchString(aclID) {
		return nil, errors.New("expected the existing Fastly ACL ID")
	}
	file, diags := hclsyntax.ParseConfig(source, "fixture.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, errors.New("invalid fixture HCL")
	}
	body := file.Body.(*hclsyntax.Body)
	if len(body.Attributes) != 0 || len(body.Blocks) != 2 {
		return nil, errors.New("expected just one Compute ACL and its entries resource")
	}
	var parent, child *hclsyntax.Block
	for _, b := range body.Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 || !hclsyntax.ValidIdentifier(b.Labels[1]) || len(b.Body.Blocks) != 0 {
			return nil, errors.New("expected two named resources with no nested blocks")
		}
		switch b.Labels[0] {
		case "fastly_compute_acl":
			parent = b
		case "fastly_compute_acl_entries":
			child = b
		}
	}
	if parent == nil || child == nil || len(parent.Body.Attributes) != 1 {
		return nil, errors.New("unsupported fixture resource or parent attributes")
	}
	name, err := constant(parent, "name")
	if err != nil || name.Type() != cty.String || name.AsString() == "" {
		return nil, errors.New("expected a nonempty literal ACL name")
	}
	for key := range child.Body.Attributes {
		switch key {
		case "entries", "compute_acl_id", "manage_entries":
		default:
			return nil, errors.New("unsupported entries attribute")
		}
	}
	flag := child.Body.Attributes["manage_entries"]
	if flag != nil {
		literal, ok := flag.Expr.(*hclsyntax.LiteralValueExpr)
		if !ok || !literal.Val.RawEquals(cty.True) {
			flag = nil
		}
	}
	if flag == nil {
		return nil, fmt.Errorf("fastly_compute_acl_entries.%s requires explicit manage_entries = true for automatic migration", child.Labels[1])
	}
	parentRef := child.Body.Attributes["compute_acl_id"]
	if parentRef == nil {
		return nil, errors.New("missing compute_acl_id")
	}
	t, d := hcl.AbsTraversalForExpr(parentRef.Expr)
	if d.HasErrors() || len(t) != 3 || t.RootName() != "fastly_compute_acl" ||
		!attribute(t[1], parent.Labels[1]) || !attribute(t[2], "id") {
		return nil, errors.New("compute_acl_id must directly reference this fixture's ACL")
	}
	entries, err := constant(child, "entries")
	if err != nil || !entries.Type().IsObjectType() || entries.LengthInt() == 0 {
		return nil, errors.New("expected a nonempty literal entries object")
	}
	var prefixes []string
	for prefix, action := range entries.AsValueMap() {
		p, err := netip.ParsePrefix(prefix)
		if err != nil || p.Masked().String() != prefix || action.IsNull() || action.Type() != cty.String ||
			(action.AsString() != "ALLOW" && action.AsString() != "BLOCK") {
			return nil, errors.New("entries require canonical network prefixes and ALLOW or BLOCK")
		}
		prefixes = append(prefixes, prefix)
	}
	sort.Strings(prefixes)
	out := hclwrite.NewEmptyFile()
	root := out.Body()
	p := root.AppendNewBlock("resource", []string{"fastly_acl", parent.Labels[1]})
	p.Body().SetAttributeValue("name", name)
	root.AppendNewline()
	c := root.AppendNewBlock("resource", []string{"fastly_acl_entries", child.Labels[1]})
	c.Body().SetAttributeTraversal("acl_id", hcl.Traversal{hcl.TraverseRoot{Name: "fastly_acl"}, hcl.TraverseAttr{Name: parent.Labels[1]}, hcl.TraverseAttr{Name: "id"}})
	c.Body().SetAttributeValue("entries", entries)
	for _, item := range []struct{ typ, label, id string }{
		{"fastly_acl", parent.Labels[1], aclID},
		{"fastly_acl_entries", child.Labels[1], aclID + "/entries?prefixes=" + strings.Join(prefixes, ",")},
	} {
		root.AppendNewline()
		b := root.AppendNewBlock("import", nil).Body()
		b.SetAttributeTraversal("to", hcl.Traversal{hcl.TraverseRoot{Name: item.typ}, hcl.TraverseAttr{Name: item.label}})
		b.SetAttributeValue("id", cty.StringVal(item.id))
	}
	return out.Bytes(), nil
}

func constant(b *hclsyntax.Block, key string) (cty.Value, error) {
	a := b.Body.Attributes[key]
	if a != nil && len(a.Expr.Variables()) == 0 {
		v, d := a.Expr.Value(nil)
		if !d.HasErrors() && v.IsWhollyKnown() && !v.IsNull() {
			return v, nil
		}
	}
	return cty.NilVal, fmt.Errorf("expected a known %s", key)
}

func attribute(t hcl.Traverser, name string) bool {
	a, ok := t.(hcl.TraverseAttr)
	return ok && a.Name == name
}
