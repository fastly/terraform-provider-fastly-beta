package migrate

import (
	"crypto/sha256"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"github.com/zclconf/go-cty/cty/gocty"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/rewrite"
)

type productCall struct {
	parent string
	block  *hclsyntax.Block
}
type productGraph struct {
	callers map[string][]productCall
	outputs map[string]string
}

func newProductGraph() productGraph {
	return productGraph{
		callers: make(map[string][]productCall),
		outputs: make(map[string]string),
	}
}

func repetition(body *hclsyntax.Body) string {
	for _, attr := range []string{"count", "for_each"} {
		if body.Attributes[attr] != nil {
			return attr
		}
	}
	return ""
}

func (g productGraph) recordBlock(module, file string, b *hclsyntax.Block) {
	switch b.Type {
	case "module":
		src := b.Body.Attributes["source"]
		if len(b.Labels) != 1 || src == nil {
			return
		}
		v, d := src.Expr.Value(nil)
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return
		}
		source := v.AsString()
		if source != "." && source != ".." && !strings.HasPrefix(source, "./") && !strings.HasPrefix(source, "../") {
			return
		}
		dir := path.Join(module, source)
		g.callers[dir] = append(g.callers[dir], productCall{parent: module, block: b})
	case "output":
		if len(b.Labels) == 1 {
			g.outputs[path.Join(module, b.Labels[0])] = file
		}
	}
}

func projectIDs(addr, property, mode string) string {
	switch mode {
	case "count":
		return addr + "[*]." + property
	case "for_each":
		return "{ for k, v in " + addr + " : k => v." + property + " }"
	default:
		return addr + "." + property
	}
}

// Terraform tracks a reference to an entire repeated module as depending on
// every resource in it, including the very product being imported. Use
// concrete module instance selectors so the ID depends only on its output.
func moduleIndices(b *hclsyntax.Block, remaining int) ([]string, error) {
	limitError := func() error {
		return fmt.Errorf("module.%s exceeds the per-product limit of %d module instance expansions", b.Labels[0], maxProductImports)
	}
	mode := repetition(b.Body)
	if mode == "" {
		if remaining == 0 {
			return nil, limitError()
		}
		return []string{""}, nil
	}
	expr := b.Body.Attributes[mode].Expr
	problem := fmt.Errorf("cannot resolve %s instance keys for module.%s offline; use static module keys or import those products manually", mode, b.Labels[0])
	if mode == "count" {
		v, d := expr.Value(nil)
		var n int
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || gocty.FromCtyValue(v, &n) != nil || n < 0 {
			return nil, problem
		}
		if n > remaining {
			return nil, limitError()
		}
		indices := make([]string, n)
		for i := range indices {
			indices[i] = "[" + strconv.Itoa(i) + "]"
		}
		return indices, nil
	}
	// Map values may be unknown. Only keys determine module addresses.
	if obj, ok := expr.(*hclsyntax.ObjectConsExpr); ok {
		if len(obj.Items) > remaining {
			return nil, limitError()
		}
		seen := map[string]bool{}
		var keys []string
		for _, item := range obj.Items {
			k, d := item.KeyExpr.Value(nil)
			if d.HasErrors() || !k.IsKnown() || k.IsNull() {
				return nil, problem
			}
			k, err := convert.Convert(k, cty.String)
			if err != nil || seen[k.AsString()] {
				return nil, problem
			}
			seen[k.AsString()] = true
			keys = append(keys, "["+string(hclwrite.TokensForValue(k).Bytes())+"]")
		}
		slices.Sort(keys)
		return keys, nil
	}
	call, ok := expr.(*hclsyntax.FunctionCallExpr)
	if !ok || call.Name != "toset" || len(call.Args) != 1 || call.ExpandFinal {
		return nil, problem
	}
	v, d := call.Args[0].Value(nil)
	if d.HasErrors() || !v.IsWhollyKnown() || v.IsNull() {
		return nil, problem
	}
	v, err := convert.Convert(v, cty.Set(cty.DynamicPseudoType))
	if err != nil {
		return nil, problem
	}
	if v.LengthInt() > remaining {
		return nil, limitError()
	}
	var keys []string
	for _, k := range v.AsValueSlice() {
		if k.IsNull() || k.Type() != cty.String {
			return nil, problem
		}
		keys = append(keys, "["+string(hclwrite.TokensForValue(k).Bytes())+"]")
	}
	return keys, nil
}

// Explicit module paths multiply across nesting; bound source expansion.
const maxProductImports = 4096

type productRoute struct {
	module, address, output, value string
}

func (g productGraph) productImports(module, target, service, mode string) ([]rewrite.Edit, error) {
	route := productRoute{
		module: module, address: target,
		output: "fastly_migrate_" + strings.ReplaceAll(service, ".", "_") + "_id", value: projectIDs(service, "id", mode),
	}
	var edits []rewrite.Edit
	remaining := maxProductImports
	var visit func(productRoute, []string) error
	visit = func(r productRoute, ancestors []string) error {
		if slices.Contains(ancestors, r.module) {
			return fmt.Errorf("cyclic local module calls for %s", target)
		}
		if r.module == "." {
			edits = append(edits, rootProductImport(r.address, r.value, mode))
			return nil
		}
		if file := g.outputs[path.Join(r.module, r.output)]; file != "" {
			return fmt.Errorf("product identity output %s already exists in %s", r.output, file)
		}
		edits = append(edits, rewrite.ProductIDOutput{File: migrationFileForModule(r.module), Name: r.output, Value: r.value})
		if len(g.callers[r.module]) == 0 {
			return fmt.Errorf("cannot identify a root module call for %s", r.module)
		}
		for _, call := range g.callers[r.module] {
			indices, err := moduleIndices(call.block, remaining)
			if err != nil {
				return err
			}
			// Charge each module instance before descending, even if no route
			// through that instance ultimately reaches the root.
			remaining -= len(indices)
			name := "module." + call.block.Labels[0]
			for _, index := range indices {
				instance := name + index
				out := r.output + "__" + call.block.Labels[0]
				if index != "" {
					hash := sha256.Sum256([]byte(index))
					out += fmt.Sprintf("_%x", hash[:8])
				}
				parent := productRoute{module: call.parent, address: instance + "." + r.address, output: out, value: instance + "." + r.output}
				if err := visit(parent, append(ancestors, r.module)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(route, nil); err != nil {
		return nil, err
	}
	return edits, nil
}

func rootProductImport(address, ids, mode string) rewrite.AddImport {
	imp := rewrite.AddImport{File: "migration.tf", To: address, IDExpression: ids}
	switch mode {
	case "for_each":
		imp.ForEach = ids
		imp.To += "[each.key]"
		imp.IDExpression = "each.value"
	case "count":
		imp.ForEach = "{ for i, id in " + ids + " : i => { index = i, id = id } }"
		imp.To += "[each.value.index]"
		imp.IDExpression = "each.value.id"
	}
	return imp
}
