package rewrite

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// AddMoved appends a Terraform moved block for a validated absolute address.
// An identical existing block is a no-op; conflicting addresses are rejected.
type AddMoved struct {
	File string
	From string
	To   string
}

func (e AddMoved) file() string    { return e.File }
func (e AddMoved) canCreate() bool { return true }

func (e AddMoved) apply(source []byte, filename string) ([]byte, error) {
	if err := checkTraversal(e.From); err != nil {
		return nil, fmt.Errorf("moved.from: %w", err)
	}
	if err := checkTraversal(e.To); err != nil {
		return nil, fmt.Errorf("moved.to: %w", err)
	}
	body, err := parseBody(source, filename)
	if err != nil {
		return nil, err
	}
	for _, block := range body.Blocks {
		if block.Type != "moved" {
			continue
		}
		from, okFrom := expressionSource(source, block.Body, "from")
		to, okTo := expressionSource(source, block.Body, "to")
		if !okFrom || !okTo {
			return nil, fmt.Errorf("existing moved block lacks from/to")
		}
		if from == e.From && to == e.To {
			return source, nil
		}
		if from == e.From || to == e.To {
			return nil, fmt.Errorf("conflicting moved block for %q -> %q", e.From, e.To)
		}
	}
	return appendBlock(source, fmt.Sprintf("moved {\n  from = %s\n  to   = %s\n}\n", e.From, e.To)), nil
}

// ProductImportVersion covers import.for_each (1.7) and cross-type service moves (1.8).
const ProductImportVersion = ">= 1.8.0"

// RequireProductImportVersion adds a root CLI constraint for the generated imports.
// Terraform intersects required_version declarations, preserving all user constraints.
type RequireProductImportVersion struct{}

func (RequireProductImportVersion) file() string    { return "migration.tf" }
func (RequireProductImportVersion) canCreate() bool { return true }

func (RequireProductImportVersion) apply(source []byte, filename string) ([]byte, error) {
	body, err := parseBody(source, filename)
	if err != nil {
		return nil, err
	}
	value := strconv.Quote(ProductImportVersion)
	for _, block := range body.Blocks {
		if block.Type == "terraform" {
			if expr, ok := expressionSource(source, block.Body, "required_version"); ok && expr == value {
				return source, nil
			}
		}
	}
	return appendBlock(source, "terraform {\n  required_version = "+value+"\n}\n"), nil
}

// AddImport appends a Terraform import block. IDExpression is an HCL
// expression, not an evaluated value: it can be a quoted string, variable,
// or service ID reference. Its tokens are preserved exactly.
type AddImport struct {
	File         string
	To           string
	IDExpression string
	ForEach      string
}

func (e AddImport) file() string    { return e.File }
func (e AddImport) canCreate() bool { return true }

func (e AddImport) apply(source []byte, filename string) ([]byte, error) {
	var prefix string
	address := e.To
	if e.ForEach != "" {
		address = strings.TrimSuffix(strings.TrimSuffix(address, "[each.key]"), "[each.value.index]")
		if address == e.To {
			return nil, fmt.Errorf("expected indexed import destination")
		}
		if _, d := hclsyntax.ParseExpression([]byte(e.ForEach), filename, hcl.InitialPos); d.HasErrors() {
			return nil, fmt.Errorf("invalid import.for_each expression")
		}
		prefix = "  for_each = " + e.ForEach + "\n"
	}
	if err := checkTraversal(address); err != nil {
		return nil, fmt.Errorf("import.to: %w", err)
	}
	if strings.TrimSpace(e.IDExpression) == "" {
		return nil, fmt.Errorf("import.id is required")
	}
	_, diags := hclsyntax.ParseExpression([]byte(e.IDExpression), "import-id", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, fmt.Errorf("invalid import.id expression: %s", diags.Error())
	}
	body, err := parseBody(source, filename)
	if err != nil {
		return nil, err
	}
	for _, block := range body.Blocks {
		if block.Type != "import" {
			continue
		}
		to, hasTo := expressionSource(source, block.Body, "to")
		if !hasTo {
			return nil, fmt.Errorf("existing import block lacks to")
		}
		if to != e.To {
			continue
		}
		id, hasID := expressionSource(source, block.Body, "id")
		if !hasID {
			return nil, fmt.Errorf("existing import block for %q lacks id", e.To)
		}
		each, _ := expressionSource(source, block.Body, "for_each")
		if each == e.ForEach && id == strings.TrimSpace(e.IDExpression) {
			return source, nil
		}
		return nil, fmt.Errorf("conflicting import block for %q", e.To)
	}
	return appendBlock(source, fmt.Sprintf("import {\n%s  to = %s\n  id = %s\n}\n", prefix, e.To, e.IDExpression)), nil
}

func checkTraversal(address string) error {
	if strings.TrimSpace(address) != address || address == "" {
		return fmt.Errorf("address must be a non-empty absolute traversal")
	}
	_, diags := hclsyntax.ParseTraversalAbs([]byte(address), "address", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return fmt.Errorf("invalid address %q: %s", address, diags.Error())
	}
	return nil
}

func expressionSource(source []byte, body *hclsyntax.Body, name string) (string, bool) {
	attr := body.Attributes[name]
	if attr == nil {
		return "", false
	}
	span := attr.Expr.Range()
	if span.Start.Byte < 0 || span.End.Byte > len(source) {
		return "", false
	}
	return strings.TrimSpace(string(source[span.Start.Byte:span.End.Byte])), true
}

func appendBlock(source []byte, block string) []byte {
	out := bytes.Clone(source)
	if len(out) > 0 {
		if out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}
		if !bytes.HasSuffix(out, []byte("\n\n")) {
			out = append(out, '\n')
		}
	}
	return append(out, block...)
}
