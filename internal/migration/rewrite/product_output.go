package rewrite

import (
	"fmt"

	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// ProductIDOutput exposes only the service IDs needed for a root import.
// Multiple products on the same service share the generated output.
type ProductIDOutput struct{ File, Name, Value string }

func (e ProductIDOutput) file() string    { return e.File }
func (e ProductIDOutput) canCreate() bool { return true }
func (e ProductIDOutput) apply(source []byte, file string) ([]byte, error) {
	body, err := parseBody(source, file)
	if err != nil {
		return nil, err
	}
	if !hclsyntax.ValidIdentifier(e.Name) {
		return nil, fmt.Errorf("invalid product identity output name")
	}
	for _, b := range body.Blocks {
		if b.Type == "output" && len(b.Labels) == 1 && b.Labels[0] == e.Name {
			if value, ok := expressionSource(source, b.Body, "value"); ok && value == e.Value {
				return source, nil
			}
			return nil, fmt.Errorf("conflicting product identity output %s", e.Name)
		}
	}
	return appendBlock(source, fmt.Sprintf("output %q {\n  value = %s\n}\n", e.Name, e.Value)), nil
}
