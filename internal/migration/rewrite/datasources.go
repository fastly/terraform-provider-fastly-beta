package rewrite

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// DataSourceReference is one syntax-confirmed expression that reads a data source.
type DataSourceReference struct {
	Type, Name string
	// Attribute is the first attribute read from the data source, if any.
	Attribute string
	// PositionalIndex reports that Attribute is indexed by position or by a
	// dynamic key rather than iterated or splatted.
	PositionalIndex bool
	TypeRange       hcl.Range
	Range           hcl.Range
}

// DataSourceReferences returns every data source reference in a file. It
// follows lexical scope, so iterator variables never match.
func DataSourceReferences(body *hclsyntax.Body) []DataSourceReference {
	var refs []DataSourceReference
	var walk func(*hclsyntax.Body)
	walk = func(b *hclsyntax.Body) {
		for _, attr := range b.Attributes {
			for _, c := range freeChains(attr.Expr) {
				if ref, ok := dataSourceReference(c); ok {
					refs = append(refs, ref)
				}
			}
		}
		for _, block := range b.Blocks {
			walk(block.Body)
		}
	}
	walk(body)
	sort.Slice(refs, func(i, j int) bool { return refs[i].Range.Start.Byte < refs[j].Range.Start.Byte })
	return refs
}

func dataSourceReference(c referenceChain) (DataSourceReference, bool) {
	if c.root != "data" || len(c.steps) < 2 || c.steps[0].name == "" || c.steps[1].name == "" {
		return DataSourceReference{}, false
	}
	typeRange := c.steps[0].rng
	typeRange.Start.Byte = typeRange.End.Byte - len(c.steps[0].name)
	typeRange.Start.Column = typeRange.End.Column - len(c.steps[0].name)
	ref := DataSourceReference{
		Type: c.steps[0].name, Name: c.steps[1].name,
		TypeRange: typeRange,
		Range:     hcl.Range{Filename: c.rng.Filename, Start: c.rng.Start, End: c.rng.End},
	}
	for _, step := range c.steps {
		if step.rng.End.Byte > ref.Range.End.Byte {
			ref.Range.End = step.rng.End
		}
	}
	tail := instanceTail(c.steps[2:])
	if len(tail) != 0 && tail[0].name != "" {
		ref.Attribute = tail[0].name
		ref.PositionalIndex = len(tail) > 1 && tail[1].name == "" && !tail[1].splat
	}
	return ref, true
}

// RenameDataSources renames data source declarations and every reference to
// them in one file. It leaves labels, arguments, aliases and comments alone.
type RenameDataSources struct {
	File    string
	Renames map[string]string // legacy type to target type
}

func (e RenameDataSources) file() string    { return e.File }
func (e RenameDataSources) canCreate() bool { return false }

func (e RenameDataSources) apply(source []byte, filename string) ([]byte, error) {
	body, err := parseBody(source, filename)
	if err != nil {
		return nil, err
	}
	var edits []replacement
	for legacy, target := range e.Renames {
		if err := validateIdentifier(target); err != nil {
			return nil, err
		}
		for _, block := range body.Blocks {
			if block.Type != "data" || len(block.Labels) != 2 || block.Labels[0] != legacy {
				continue
			}
			if findDataSource(body, target, block.Labels[1]) != nil {
				return nil, fmt.Errorf("target data source %s.%s already exists", target, block.Labels[1])
			}
			loc := block.LabelRanges[0]
			edits = append(edits, replacement{loc.Start.Byte, loc.End.Byte, []byte(strconv.Quote(target))})
		}
	}
	for _, ref := range DataSourceReferences(body) {
		if target, ok := e.Renames[ref.Type]; ok {
			edits = append(edits, replacement{ref.TypeRange.Start.Byte, ref.TypeRange.End.Byte, []byte(target)})
		}
	}
	return replace(source, edits)
}

func findDataSource(body *hclsyntax.Body, typ, name string) *hclsyntax.Block {
	for _, block := range body.Blocks {
		if block.Type == "data" && len(block.Labels) == 2 && block.Labels[0] == typ && block.Labels[1] == name {
			return block
		}
	}
	return nil
}
