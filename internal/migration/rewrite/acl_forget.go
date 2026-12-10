package rewrite

import (
	"bytes"
	"fmt"
)

// ACLForget removes the source declaration. The planner always pairs this
// with AddACLRemoval in the same immutable rewrite plan.
type ACLForget struct {
	File string
	Name string
}

func (e ACLForget) file() string    { return e.File }
func (e ACLForget) canCreate() bool { return false }

func (e ACLForget) apply(source []byte, filename string) ([]byte, error) {
	b, err := requireResource(source, filename, "fastly_compute_acl_entries", e.Name)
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

// AddACLRemoval records the old address alongside the ACL's moved block.
type AddACLRemoval struct {
	File string
	Name string
}

func (e AddACLRemoval) file() string    { return e.File }
func (e AddACLRemoval) canCreate() bool { return true }

func (e AddACLRemoval) apply(source []byte, _ string) ([]byte, error) {
	if err := validateIdentifier(e.Name); err != nil {
		return nil, err
	}
	return appendBlock(source, fmt.Sprintf("removed {\n  from = fastly_compute_acl_entries.%s\n  lifecycle {\n    destroy = false\n  }\n}\n", e.Name)), nil
}
