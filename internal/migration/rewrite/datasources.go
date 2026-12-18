package rewrite

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

// DataSourceField is a named field read from a data source result.
type DataSourceField struct {
	Name string
	// Range covers only the identifier, not the leading dot. For a quoted
	// key it covers the whole index, brackets included, and Quoted is set.
	Range  hcl.Range
	Quoted bool
}

// DataSourceReference is one syntax-confirmed expression that reads a data source.
type DataSourceReference struct {
	Type, Name string
	// Attribute is the first attribute read from the data source, if any.
	Attribute      string
	AttributeRange hcl.Range
	// AttributeQuoted reports that Attribute was written as ["name"], in
	// which case AttributeRange covers the whole index.
	AttributeQuoted bool
	// PositionalIndex reports that Attribute is indexed by position or by a
	// dynamic key rather than iterated or splatted.
	PositionalIndex bool
	// NestedReads are fields read from the elements of Attribute, either
	// directly (signals[0].tag_name) or through a for expression iterator.
	NestedReads []DataSourceField
	// Iterated reports that this entry describes reads through a for
	// expression iterator, whose collection is reported separately.
	Iterated bool
	// KeyVariableRead reports that the key variable of the for expression is
	// used, which depends on whether the collection is a list or a set.
	KeyVariableRead bool
	// Call reports that the reference describes reads of the result of
	// element(...) or one(...) rather than the data source expression itself.
	Call      bool
	TypeRange hcl.Range
	Range     hcl.Range
}

// DataSourceReferences returns every data source reference in a file. It
// follows lexical scope, so iterator variables never match the data root.
func DataSourceReferences(body *hclsyntax.Body) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body)
	walk = func(b *hclsyntax.Body) {
		for _, attr := range b.Attributes {
			free := make(map[int]bool)
			for _, c := range freeChains(attr.Expr) {
				free[c.rng.Start.Byte] = true
				if ref, ok := dataSourceReference(c); ok {
					refs = append(refs, ref)
				}
			}
			_ = hclsyntax.VisitAll(attr.Expr, func(node hclsyntax.Node) hcl.Diagnostics {
				if loop, ok := node.(*hclsyntax.ForExpr); ok {
					if ref, ok := iteratedReads(loop, free); ok {
						refs = append(refs, ref)
					}
				}
				return nil
			})
		}
		for _, block := range b.Blocks {
			walk(block.Body)
		}
	}
	walk(body)
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Range.Start.Byte < refs[j].Range.Start.Byte })
	return refs
}

// isField reports whether the step names a field, either as .name or ["name"].
func (s referenceStep) isField() bool { return s.name != "" || s.key != "" }

func stepField(step referenceStep) DataSourceField {
	if step.name == "" {
		return DataSourceField{Name: step.key, Range: step.rng, Quoted: true}
	}
	r := step.rng
	r.Start.Byte = r.End.Byte - len(step.name)
	r.Start.Column = r.End.Column - len(step.name)
	return DataSourceField{Name: step.name, Range: r}
}

// dataSourceInstanceTail drops one count or for_each instance selector. A
// string key is an instance selector only when a field follows it, because
// otherwise ["attribute"] is indistinguishable from an attribute read.
func dataSourceInstanceTail(tail []referenceStep) []referenceStep {
	if len(tail) == 0 || tail[0].name != "" {
		return tail
	}
	if tail[0].key != "" && (len(tail) == 1 || !tail[1].isField()) {
		return tail
	}
	return tail[1:]
}

func dataSourceReference(c referenceChain) (DataSourceReference, bool) {
	if c.root != "data" || len(c.steps) < 2 || c.steps[0].name == "" || c.steps[1].name == "" {
		return DataSourceReference{}, false
	}
	typeField := stepField(c.steps[0])
	ref := DataSourceReference{
		Type: c.steps[0].name, Name: c.steps[1].name,
		TypeRange: typeField.Range,
		Range:     hcl.Range{Filename: c.rng.Filename, Start: c.rng.Start, End: c.rng.End},
	}
	for _, step := range c.steps {
		if step.rng.End.Byte > ref.Range.End.Byte {
			ref.Range.End = step.rng.End
		}
	}
	tail := dataSourceInstanceTail(c.steps[2:])
	if len(tail) == 0 || !tail[0].isField() {
		return ref, true
	}
	attribute := stepField(tail[0])
	ref.Attribute, ref.AttributeRange, ref.AttributeQuoted = attribute.Name, attribute.Range, attribute.Quoted
	rest := tail[1:]
	ref.PositionalIndex = len(rest) > 0 && rest[0].name == "" && !rest[0].splat
	// Fields count as element reads only after an index or splat selects an element.
	if len(rest) > 0 && rest[0].name == "" {
		for _, step := range rest[1:] {
			if step.isField() {
				ref.NestedReads = append(ref.NestedReads, stepField(step))
				break
			}
		}
	}
	return ref, true
}

// iteratedReads reports fields read from the iterator of a for expression
// whose collection is an attribute of a data source. The collection must be
// a free reference of the enclosing expression, so a collection rooted at an
// outer iterator named data is not mistaken for a data source.
func iteratedReads(loop *hclsyntax.ForExpr, free map[int]bool) (DataSourceReference, bool) {
	chain, ok := expressionChain(loop.CollExpr, nil)
	if !ok || !free[chain.rng.Start.Byte] {
		return DataSourceReference{}, false
	}
	ref, ok := dataSourceReference(chain)
	if !ok || ref.Attribute == "" {
		return DataSourceReference{}, false
	}
	ref.NestedReads, ref.PositionalIndex, ref.Iterated = nil, false, true
	var exprs []hclsyntax.Expression
	for _, e := range []hclsyntax.Expression{loop.KeyExpr, loop.ValExpr, loop.CondExpr} {
		if e != nil {
			exprs = append(exprs, e)
		}
	}
	for _, e := range exprs {
		for _, c := range freeChains(e) {
			if c.root == loop.ValVar && len(c.steps) > 0 && c.steps[0].isField() {
				ref.NestedReads = append(ref.NestedReads, stepField(c.steps[0]))
			}
			if loop.KeyVar != "" && c.root == loop.KeyVar {
				ref.KeyVariableRead = true
			}
		}
	}
	return ref, len(ref.NestedReads) != 0 || ref.KeyVariableRead
}

// DataSourceCallReads returns reads that go through element(...), one(...),
// tolist(...) or a projection (splat or for expression) of a data source
// attribute. element, an index of tolist, and an index of a projection select
// by position (PositionalIndex). Fields read from the result of element or one
// are reported as NestedReads. These references only ever need field edits.
func DataSourceCallReads(body *hclsyntax.Body) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body)
	walk = func(b *hclsyntax.Body) {
		for _, attr := range b.Attributes {
			free := make(map[int]bool)
			for _, c := range freeChains(attr.Expr) {
				free[c.rng.Start.Byte] = true
			}
			add := func(collection hclsyntax.Expression, whole hcl.Range, positional bool, fields []referenceStep) {
				chain, ok := expressionChain(collection, nil)
				if !ok || !free[chain.rng.Start.Byte] {
					return
				}
				ref, ok := dataSourceReference(chain)
				if !ok || ref.Attribute == "" {
					return
				}
				ref.PositionalIndex, ref.NestedReads, ref.Range, ref.Call = positional, nil, whole, true
				for _, step := range fields {
					if step.isField() {
						ref.NestedReads = append(ref.NestedReads, stepField(step))
						break
					}
				}
				if positional || len(ref.NestedReads) != 0 {
					refs = append(refs, ref)
				}
			}
			_ = hclsyntax.VisitAll(attr.Expr, func(node hclsyntax.Node) hcl.Diagnostics {
				switch e := node.(type) {
				case *hclsyntax.FunctionCallExpr:
					if (e.Name == "element" || e.Name == "one") && len(e.Args) > 0 {
						add(unwrapToList(e.Args[0]), e.Range(), e.Name == "element", nil)
					}
				case *hclsyntax.IndexExpr:
					if collection, ok := positionalCollection(e.Collection); ok {
						add(collection, e.Range(), true, nil)
					}
				case *hclsyntax.RelativeTraversalExpr:
					steps, _ := appendTraversal(referenceChain{}, e.Traversal)
					if call, ok := unparen(e.Source).(*hclsyntax.FunctionCallExpr); ok && (call.Name == "element" || call.Name == "one") && len(call.Args) > 0 {
						add(unwrapToList(call.Args[0]), call.Range(), false, steps.steps)
					} else if _, isIndex := e.Traversal[0].(hcl.TraverseIndex); isIndex {
						if collection, ok := positionalCollection(e.Source); ok {
							add(collection, e.Range(), true, steps.steps[1:])
						}
					}
				}
				return nil
			})
		}
		for _, block := range b.Blocks {
			walk(block.Body)
		}
	}
	walk(body)
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Range.Start.Byte < refs[j].Range.Start.Byte })
	return refs
}

func unparen(expr hclsyntax.Expression) hclsyntax.Expression {
	for {
		p, ok := expr.(*hclsyntax.ParenthesesExpr)
		if !ok {
			return expr
		}
		expr = p.Expression
	}
}

// positionalCollection returns the expression whose data source attribute
// supplies the order of a derived list: tolist(x), x[*].f or [for v in x : ...].
// Indexing such a list by position depends on the order of x.
func positionalCollection(expr hclsyntax.Expression) (hclsyntax.Expression, bool) {
	switch e := unparen(expr).(type) {
	case *hclsyntax.FunctionCallExpr:
		if e.Name == "tolist" && len(e.Args) == 1 {
			return e.Args[0], true
		}
	case *hclsyntax.SplatExpr:
		return e, true
	case *hclsyntax.ForExpr:
		if e.KeyExpr == nil {
			return e.CollExpr, true
		}
	}
	return nil, false
}

func unwrapToList(expr hclsyntax.Expression) hclsyntax.Expression {
	if call, ok := expr.(*hclsyntax.FunctionCallExpr); ok && call.Name == "tolist" && len(call.Args) == 1 {
		return call.Args[0]
	}
	return expr
}

// RenameDataSources renames data source declarations, renamed result fields
// and every reference to them in one file. It leaves labels, arguments,
// aliases and comments alone.
type RenameDataSources struct {
	File     string
	Mappings map[string]compatibility.DataSourceMapping // by legacy type
}

func (e RenameDataSources) file() string    { return e.File }
func (e RenameDataSources) canCreate() bool { return false }

func (e RenameDataSources) apply(source []byte, filename string) ([]byte, error) {
	body, err := parseBody(source, filename)
	if err != nil {
		return nil, err
	}
	var edits []replacement
	for legacy, mapping := range e.Mappings {
		if mapping.To == legacy {
			continue
		}
		if err := validateIdentifier(mapping.To); err != nil {
			return nil, err
		}
		for _, block := range body.Blocks {
			if block.Type != "data" || len(block.Labels) != 2 || block.Labels[0] != legacy {
				continue
			}
			if findDataSource(body, mapping.To, block.Labels[1]) != nil {
				return nil, fmt.Errorf("target data source %s.%s already exists", mapping.To, block.Labels[1])
			}
			loc := block.LabelRanges[0]
			edits = append(edits, replacement{loc.Start.Byte, loc.End.Byte, []byte(strconv.Quote(mapping.To))})
		}
	}
	for _, ref := range append(DataSourceReferences(body), DataSourceCallReads(body)...) {
		mapping, ok := e.Mappings[ref.Type]
		if !ok {
			continue
		}
		if !ref.Iterated && !ref.Call && mapping.To != ref.Type {
			edits = append(edits, replacement{ref.TypeRange.Start.Byte, ref.TypeRange.End.Byte, []byte(mapping.To)})
		}
		if target, ok := mapping.Attributes[ref.Attribute]; ok && target != ref.Attribute && !ref.Iterated && !ref.Call {
			edit, err := fieldEdit(source, filename, DataSourceField{Name: ref.Attribute, Range: ref.AttributeRange, Quoted: ref.AttributeQuoted}, target)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
		}
		for _, field := range ref.NestedReads {
			target, ok := mapping.NestedAttributes[ref.Attribute][field.Name]
			if !ok {
				continue
			}
			edit, err := fieldEdit(source, filename, field, target)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
		}
	}
	return replace(source, edits)
}

// fieldEdit replaces a field name. A quoted key is located inside its index,
// so whitespace around the string and the brackets are kept.
func fieldEdit(source []byte, filename string, field DataSourceField, target string) (replacement, error) {
	start, end := field.Range.Start.Byte, field.Range.End.Byte
	if field.Quoted {
		inner := bytes.Index(source[start:end], []byte(strconv.Quote(field.Name)))
		if inner < 0 {
			return replacement{}, fmt.Errorf("cannot locate quoted key %q in %s", field.Name, filename)
		}
		start, end = start+inner+1, start+inner+1+len(field.Name)
	}
	return replacement{start, end, []byte(target)}, nil
}

func findDataSource(body *hclsyntax.Body, typ, name string) *hclsyntax.Block {
	for _, block := range body.Blocks {
		if block.Type == "data" && len(block.Labels) == 2 && block.Labels[0] == typ && block.Labels[1] == name {
			return block
		}
	}
	return nil
}
