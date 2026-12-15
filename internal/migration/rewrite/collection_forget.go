package rewrite

import (
	"bytes"
	"fmt"
)

// CollectionForget removes the source declaration. The planner always pairs this
// with AddCollectionRemoval in the same immutable rewrite plan.
type CollectionForget struct {
	File string
	Type string
	Name string
}

// Address is the root-module resource address shown for confirmation.
func (e CollectionForget) Address() string { return e.Type + "." + e.Name }

func (e CollectionForget) file() string    { return e.File }
func (e CollectionForget) canCreate() bool { return false }

func (e CollectionForget) apply(source []byte, filename string) ([]byte, error) {
	b, err := requireResource(source, filename, e.Type, e.Name)
	if err != nil {
		return nil, err
	}
	r := b.Range()
	start, end := r.Start.Byte, r.End.Byte
	// Consume only complete trailing blank lines at EOF. Keep inline comments.
	if len(bytes.TrimSpace(source[end:])) == 0 {
		prefix := bytes.TrimRight(source[:start], "\r\n")
		if len(prefix) == 0 {
			return nil, nil
		}
		return append(bytes.Clone(prefix), source[end:]...), nil
	}
	return replace(source, []replacement{{start: start, end: end}})
}

// AddCollectionRemoval records the old address in the migration history.
type AddCollectionRemoval struct {
	File string
	Type string
	Name string
}

func (e AddCollectionRemoval) file() string    { return e.File }
func (e AddCollectionRemoval) canCreate() bool { return true }

func (e AddCollectionRemoval) apply(source []byte, _ string) ([]byte, error) {
	if err := validateIdentifier(e.Type); err != nil {
		return nil, err
	}
	if err := validateIdentifier(e.Name); err != nil {
		return nil, err
	}
	return appendBlock(source, fmt.Sprintf("removed {\n  from = %s.%s\n  lifecycle {\n    destroy = false\n  }\n}\n", e.Type, e.Name)), nil
}
