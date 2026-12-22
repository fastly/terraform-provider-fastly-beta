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
	Call bool
	// Self reports that the data source is read through self inside its own
	// block, so the type has no label to rename at this location.
	Self bool
	// Alias reports that the data source is read through a local that is
	// exactly one of its attributes. The declaration of the local carries the
	// type and attribute edits; only fields read here are renamed.
	Alias bool
	chain referenceChain
	// OrderUse describes the expression that consumes the attribute in a way
	// that depends on its order, for example "slice(...)".
	OrderUse  string
	TypeRange hcl.Range
	Range     hcl.Range
}

// resolver maps chains that name a data source indirectly onto the
// data.<type>.<name> chain they stand for: self inside the data block's own
// conditions, and a local that is exactly one data source attribute.
type resolver struct {
	self    [2]string
	aliases map[string]DataSourceReference
}

type indirection int

const (
	direct indirection = iota
	viaSelf
	viaAlias
)

func (r resolver) resolve(c referenceChain) (referenceChain, indirection) {
	switch {
	case c.root == "self" && r.self[0] != "":
		c.root = "data"
		c.steps = append([]referenceStep{{name: r.self[0]}, {name: r.self[1]}}, c.steps...)
		return c, viaSelf
	case c.root == "local" && len(c.steps) > 0 && c.steps[0].name != "":
		alias, ok := r.aliases[c.steps[0].name]
		if !ok {
			return c, direct
		}
		c.root = "data"
		c.steps = append(append([]referenceStep(nil), alias.chain.steps...), c.steps[1:]...)
		return c, viaAlias
	}
	return c, direct
}

func (r resolver) inside(block *hclsyntax.Block) resolver {
	if block.Type == "data" && len(block.Labels) == 2 {
		r.self = [2]string{block.Labels[0], block.Labels[1]}
	}
	return r
}

// mark records how a reference reached its data source. The type label and
// the attribute are renamed where they are declared, never at a read through
// self or an alias.
func mark(ref DataSourceReference, via indirection) DataSourceReference {
	switch via {
	case viaSelf:
		ref.Self, ref.TypeRange = true, hcl.Range{}
	case viaAlias:
		ref.Alias, ref.TypeRange, ref.AttributeRange = true, hcl.Range{}, hcl.Range{}
	case direct:
	}
	return ref
}

// DataSourceReferences returns every data source reference in a file. It
// follows lexical scope, so iterator variables never match the data root.
func DataSourceReferences(body *hclsyntax.Body, forEach map[string]bool, aliases map[string]DataSourceReference) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body, resolver)
	walk = func(b *hclsyntax.Body, res resolver) {
		for _, attr := range b.Attributes {
			free := make(map[int]bool)
			for _, c := range freeChains(attr.Expr) {
				free[c.rng.Start.Byte] = true
				resolved, via := res.resolve(c)
				if ref, ok := dataSourceReference(resolved, forEach); ok {
					refs = append(refs, mark(ref, via))
				}
			}
			_ = hclsyntax.VisitAll(attr.Expr, func(node hclsyntax.Node) hcl.Diagnostics {
				if loop, ok := node.(*hclsyntax.ForExpr); ok {
					if ref, ok := iteratedReads(loop, free, forEach, res); ok {
						refs = append(refs, ref)
					}
				}
				return nil
			})
		}
		for _, block := range b.Blocks {
			if ref, ok := dynamicReads(block, forEach, res); ok {
				refs = append(refs, ref)
			}
			walk(block.Body, res.inside(block))
		}
	}
	walk(body, resolver{aliases: aliases})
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

// dataSourceInstanceTail drops one instance selector. An index or splat that
// is not a string key selects a count or for_each instance. A string key
// selects an instance only when the declaration uses for_each; otherwise it
// reads an attribute.
func dataSourceInstanceTail(tail []referenceStep, forEach bool) []referenceStep {
	if len(tail) == 0 || tail[0].name != "" || (tail[0].key != "" && !forEach) {
		return tail
	}
	return tail[1:]
}

func dataSourceReference(c referenceChain, forEach map[string]bool) (DataSourceReference, bool) {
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
	tail := dataSourceInstanceTail(c.steps[2:], forEach[ref.Type+"."+ref.Name])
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
func iteratedReads(loop *hclsyntax.ForExpr, free map[int]bool, forEach map[string]bool, res resolver) (DataSourceReference, bool) {
	chain, ok := expressionChain(elementSource(loop.CollExpr), nil)
	if !ok || !free[chain.rng.Start.Byte] {
		return DataSourceReference{}, false
	}
	chain, via := res.resolve(chain)
	ref, ok := dataSourceReference(chain, forEach)
	if !ok || ref.Attribute == "" {
		return DataSourceReference{}, false
	}
	ref = mark(ref, via)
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
func DataSourceCallReads(body *hclsyntax.Body, forEach map[string]bool, aliases map[string]DataSourceReference) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body, resolver)
	walk = func(b *hclsyntax.Body, res resolver) {
		for _, attr := range b.Attributes {
			free := make(map[int]bool)
			for _, c := range freeChains(attr.Expr) {
				free[c.rng.Start.Byte] = true
			}
			add := func(collection hclsyntax.Expression, whole hcl.Range, positional bool, fields []referenceStep) {
				chain, ok := expressionChain(elementSource(collection), nil)
				if !ok || !free[chain.rng.Start.Byte] {
					return
				}
				chain, via := res.resolve(chain)
				ref, ok := dataSourceReference(chain, forEach)
				if !ok || ref.Attribute == "" {
					return
				}
				ref = mark(ref, via)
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
						add(e.Args[0], e.Range(), e.Name == "element", nil)
					}
				case *hclsyntax.IndexExpr:
					if collection, _, ok := positionalCollection(e.Collection); ok {
						add(collection, e.Range(), true, nil)
					}
				case *hclsyntax.RelativeTraversalExpr:
					steps, _ := appendTraversal(referenceChain{}, e.Traversal)
					if call, ok := unparen(e.Source).(*hclsyntax.FunctionCallExpr); ok && (call.Name == "element" || call.Name == "one") && len(call.Args) > 0 {
						add(call.Args[0], call.Range(), false, steps.steps)
					} else if _, isIndex := e.Traversal[0].(hcl.TraverseIndex); isIndex {
						if collection, identity, ok := positionalCollection(e.Source); ok {
							// Fields of a projected element are not fields of the data source.
							var fields []referenceStep
							if identity {
								fields = steps.steps[1:]
							}
							add(collection, e.Range(), true, fields)
						}
					}
				}
				return nil
			})
		}
		for _, block := range b.Blocks {
			walk(block.Body, res.inside(block))
		}
	}
	walk(body, resolver{aliases: aliases})
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Range.Start.Byte < refs[j].Range.Start.Byte })
	return refs
}

// DataSourceLocalAliases returns the local values that are exactly one data
// source attribute, such as local.pops = data.fastly_datacenters.all.pops or
// its tolist(...) form, keyed by local name. Reads of such a local select
// elements of the data source list, in the same order.
func DataSourceLocalAliases(body *hclsyntax.Body, forEach map[string]bool) map[string]DataSourceReference {
	aliases := make(map[string]DataSourceReference)
	for _, block := range body.Blocks {
		if block.Type != "locals" {
			continue
		}
		for name, attr := range block.Body.Attributes {
			expr := unparen(attr.Expr)
			if call, ok := expr.(*hclsyntax.FunctionCallExpr); ok && call.Name == "tolist" && len(call.Args) == 1 {
				expr = unparen(call.Args[0])
			}
			chain, ok := expressionChain(expr, nil)
			if !ok || !attributeChain(chain, forEach) {
				continue
			}
			if ref, ok := dataSourceReference(chain, forEach); ok && ref.Attribute != "" {
				ref.chain = referenceChain{root: chain.root, steps: make([]referenceStep, len(chain.steps))}
				for i, step := range chain.steps {
					step.rng = hcl.Range{}
					ref.chain.steps[i] = step
				}
				aliases[name] = ref
			}
		}
	}
	return aliases
}

// attributeChain reports whether c is exactly data.<type>.<name>.<attribute>,
// with an optional count or for_each instance selector after the name.
func attributeChain(c referenceChain, forEach map[string]bool) bool {
	if c.root != "data" || len(c.steps) < 3 || c.steps[0].name == "" || c.steps[1].name == "" || c.steps[2].splat {
		return false
	}
	tail := dataSourceInstanceTail(c.steps[2:], forEach[c.steps[0].name+"."+c.steps[1].name])
	return len(tail) == 1 && tail[0].isField()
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
// supplies the order of a derived list: tolist(x), x[*] or [for v in x : ...].
// Indexing such a list by position depends on the order of x. identity
// reports that the elements are unchanged, so their fields are still fields
// of the data source.
func positionalCollection(expr hclsyntax.Expression) (collection hclsyntax.Expression, identity, ok bool) {
	switch e := unparen(expr).(type) {
	case *hclsyntax.FunctionCallExpr:
		if e.Name == "tolist" && len(e.Args) == 1 {
			return e.Args[0], true, true
		}
	case *hclsyntax.SplatExpr:
		each, valid := expressionChain(e.Each, e.Item)
		return e, valid && each.root == "" && len(each.steps) == 0, true
	case *hclsyntax.ForExpr:
		if e.KeyExpr == nil {
			value, isTraversal := unparen(e.ValExpr).(*hclsyntax.ScopeTraversalExpr)
			identity := isTraversal && len(value.Traversal) == 1 && value.Traversal.RootName() == e.ValVar
			return e.CollExpr, identity, true
		}
	}
	return nil, false, false
}

// elementSource strips the wrappers that pass elements through unchanged:
// parentheses, tolist and identity for expressions, filtered or not. Fields
// read from an element of the result are fields of the inner collection.
func elementSource(expr hclsyntax.Expression) hclsyntax.Expression {
	for {
		expr = unparen(expr)
		switch e := expr.(type) {
		case *hclsyntax.FunctionCallExpr:
			if e.Name == "tolist" && len(e.Args) == 1 {
				expr = e.Args[0]
				continue
			}
		case *hclsyntax.ForExpr:
			if collection, identity, ok := positionalCollection(e); ok && identity {
				expr = collection
				continue
			}
		}
		return expr
	}
}

// RenameDataSources renames data source declarations, renamed result fields
// and every reference to them in one file. It leaves labels, arguments,
// aliases and comments alone.
type RenameDataSources struct {
	File     string
	Mappings map[string]compatibility.DataSourceMapping // by legacy type
	// ForEach holds "type.name" for every data block in the module that uses
	// for_each, so a string key after its name is read as an instance selector.
	ForEach map[string]bool
	// Aliases holds the locals of the module that are exactly one data source
	// attribute, so a read through the local is renamed like a direct read.
	Aliases map[string]DataSourceReference
}

// DataSourceForEach returns "type.name" for each data block in body that uses
// for_each.
func DataSourceForEach(body *hclsyntax.Body) []string {
	var names []string
	for _, block := range body.Blocks {
		if block.Type == "data" && len(block.Labels) == 2 && block.Body.Attributes["for_each"] != nil {
			names = append(names, block.Labels[0]+"."+block.Labels[1])
		}
	}
	return names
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
	for _, ref := range append(DataSourceReferences(body, e.ForEach, e.Aliases), DataSourceCallReads(body, e.ForEach, e.Aliases)...) {
		mapping, ok := e.Mappings[ref.Type]
		if !ok {
			continue
		}
		if !ref.Iterated && !ref.Call && !ref.Self && !ref.Alias && mapping.To != ref.Type {
			edits = append(edits, replacement{ref.TypeRange.Start.Byte, ref.TypeRange.End.Byte, []byte(mapping.To)})
		}
		if target, ok := mapping.Attributes[ref.Attribute]; ok && target != ref.Attribute && !ref.Iterated && !ref.Call && !ref.Alias {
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
	return replace(source, uniqueReplacements(edits))
}

// uniqueReplacements drops repeats of the same edit, which arise when one
// read is reachable both as a reference chain and as the result of a call.
func uniqueReplacements(edits []replacement) []replacement {
	seen := make(map[[2]int]bool, len(edits))
	unique := edits[:0:0]
	for _, edit := range edits {
		key := [2]int{edit.start, edit.end}
		if !seen[key] {
			seen[key] = true
			unique = append(unique, edit)
		}
	}
	return unique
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

// dynamicReads reports fields read from the iterator of a dynamic block whose
// for_each is an attribute of a data source, like a for expression does for
// its iterator: <iterator>.value.<field> and <iterator>.key.
func dynamicReads(block *hclsyntax.Block, forEach map[string]bool, res resolver) (DataSourceReference, bool) {
	if block.Type != "dynamic" || len(block.Labels) != 1 {
		return DataSourceReference{}, false
	}
	each := block.Body.Attributes["for_each"]
	if each == nil {
		return DataSourceReference{}, false
	}
	chain, ok := expressionChain(elementSource(each.Expr), nil)
	if !ok {
		return DataSourceReference{}, false
	}
	free := false
	for _, c := range freeChains(each.Expr) {
		free = free || c.rng.Start.Byte == chain.rng.Start.Byte
	}
	if !free {
		return DataSourceReference{}, false
	}
	chain, via := res.resolve(chain)
	ref, ok := dataSourceReference(chain, forEach)
	if !ok || ref.Attribute == "" {
		return DataSourceReference{}, false
	}
	ref = mark(ref, via)
	iterator := block.Labels[0]
	if named := block.Body.Attributes["iterator"]; named != nil {
		if traversal, diags := hcl.AbsTraversalForExpr(named.Expr); !diags.HasErrors() {
			iterator = traversal.RootName()
		}
	}
	ref.NestedReads, ref.PositionalIndex, ref.Iterated = nil, false, true
	var scan func(*hclsyntax.Body)
	scan = func(b *hclsyntax.Body) {
		for _, attr := range b.Attributes {
			for _, c := range freeChains(attr.Expr) {
				if c.root != iterator || len(c.steps) == 0 {
					continue
				}
				switch {
				case c.steps[0].name == "key":
					ref.KeyVariableRead = true
				case c.steps[0].name == "value" && len(c.steps) > 1 && c.steps[1].isField():
					ref.NestedReads = append(ref.NestedReads, stepField(c.steps[1]))
				}
			}
		}
		for _, inner := range b.Blocks {
			scan(inner.Body)
		}
	}
	for _, inner := range block.Body.Blocks {
		if inner.Type == "content" {
			scan(inner.Body)
		}
	}
	return ref, len(ref.NestedReads) != 0 || ref.KeyVariableRead
}

// orderSafeFunctions return a result that does not depend on the order of
// their list argument.
var orderSafeFunctions = map[string]bool{"length": true, "toset": true, "contains": true, "one": true, "sort": true}

// OrderDependentUses returns the uses of the listed data source attributes,
// directly or through a local alias, whose result depends on the order of the
// list. lists maps a data source type to the attribute whose order changes.
//
// Only these uses are accepted: passing the list on unchanged (as a value or
// argument), length, toset, contains, one, sort, a splat, tolist, and a for
// expression that does not use its key variable. A splat, tolist or tuple for
// expression keeps the order, so what consumes it is checked the same way.
// Everything else, such as slice, reverse, concat or an index, is reported.
func OrderDependentUses(body *hclsyntax.Body, forEach map[string]bool, aliases map[string]DataSourceReference, lists map[string]string) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body)
	walk = func(b *hclsyntax.Body) {
		for _, attr := range b.Attributes {
			free := make(map[int]bool)
			for _, c := range freeChains(attr.Expr) {
				free[c.rng.Start.Byte] = true
			}
			var stack []hclsyntax.Node
			_ = hclsyntax.Walk(attr.Expr, orderWalker{
				enter: func(node hclsyntax.Node) {
					stack = append(stack, node)
					ref, ok := orderSource(node, free, forEach, aliases, lists)
					if !ok {
						return
					}
					if use, safe := orderUse(stack, len(stack)-1); !safe {
						ref.PositionalIndex, ref.OrderUse = true, use
						refs = append(refs, ref)
					}
				},
				exit: func() { stack = stack[:len(stack)-1] },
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

type orderWalker struct {
	enter func(hclsyntax.Node)
	exit  func()
}

func (w orderWalker) Enter(node hclsyntax.Node) hcl.Diagnostics { w.enter(node); return nil }
func (w orderWalker) Exit(hclsyntax.Node) hcl.Diagnostics       { w.exit(); return nil }

// orderSource recognizes data.<type>.<name>.<attribute> or a local alias of
// it, where the attribute is a list whose order changes.
func orderSource(node hclsyntax.Node, free map[int]bool, forEach map[string]bool, aliases map[string]DataSourceReference, lists map[string]string) (DataSourceReference, bool) {
	expr, ok := node.(hclsyntax.Expression)
	if !ok {
		return DataSourceReference{}, false
	}
	switch expr.(type) {
	case *hclsyntax.ScopeTraversalExpr, *hclsyntax.RelativeTraversalExpr:
	default:
		return DataSourceReference{}, false
	}
	chain, ok := expressionChain(expr, nil)
	if !ok || !free[chain.rng.Start.Byte] {
		return DataSourceReference{}, false
	}
	var ref DataSourceReference
	switch {
	case attributeChain(chain, forEach):
		ref, ok = dataSourceReference(chain, forEach)
	case chain.root == "local" && len(chain.steps) == 1:
		ref, ok = aliases[chain.steps[0].name]
	default:
		return DataSourceReference{}, false
	}
	if !ok || ref.Attribute == "" || lists[ref.Type] != ref.Attribute {
		return DataSourceReference{}, false
	}
	ref.Range, ref.Call, ref.Iterated, ref.NestedReads = expr.Range(), false, false, nil
	return ref, true
}

// orderUse reports whether the expression at stack[i] is consumed in a way
// that does not depend on list order. When it is not, use names the consumer.
func orderUse(stack []hclsyntax.Node, i int) (use string, safe bool) {
	if i == 0 {
		return "", true
	}
	node := stack[i]
	switch p := stack[i-1].(type) {
	case *hclsyntax.ParenthesesExpr, *hclsyntax.TemplateWrapExpr:
		return orderUse(stack, i-1)
	case *hclsyntax.TupleConsExpr, *hclsyntax.ObjectConsExpr, *hclsyntax.ObjectConsKeyExpr:
		return "", true
	case *hclsyntax.FunctionCallExpr:
		switch {
		case orderSafeFunctions[p.Name]:
			return "", true
		case p.Name == "tolist":
			return orderUse(stack, i-1)
		}
		return p.Name + "(...)", false
	case *hclsyntax.SplatExpr:
		if p.Source == node {
			return orderUse(stack, i-1)
		}
	case *hclsyntax.ConditionalExpr:
		if p.Condition != node {
			return orderUse(stack, i-1)
		}
	case *hclsyntax.ForExpr:
		if p.CollExpr != node {
			return "a for expression result", false
		}
		if p.KeyExpr != nil {
			return "", true
		}
		if p.KeyVar != "" {
			for _, e := range []hclsyntax.Expression{p.ValExpr, p.CondExpr} {
				if e == nil {
					continue
				}
				for _, c := range freeChains(e) {
					if c.root == p.KeyVar {
						return "the key variable of a for expression", false
					}
				}
			}
		}
		return orderUse(stack, i-1)
	case *hclsyntax.IndexExpr:
		return "an index", false
	}
	return "an expression", false
}
