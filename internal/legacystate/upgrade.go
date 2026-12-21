package legacystate

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Fields is a state object decoded one level deep, keyed by attribute name.
type Fields map[string]json.RawMessage

// UpgradeV0JSON implements a v0 state upgrader without a prior schema. It is
// for resources where the SDKv2 provider and earlier Framework releases both
// wrote v0 state under the same type name in shapes that can't share one prior
// schema. reshape rewrites fields into the current schema's shape and returns
// a problem description on failure. Problems must never include state values,
// which can be sensitive. Keys the current schema doesn't define are dropped.
func UpgradeV0JSON(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse, typeName, importWith string, reshape func(Fields) string) {
	fail := func(problem string) {
		resp.Diagnostics.AddError("Cannot upgrade "+typeName+" state", "This `"+typeName+"` state "+problem+
			". Back up the state first: secrets in it can't be read back after import. "+
			"Then remove it from state with a `removed` block (`lifecycle { destroy = false }`) or `terraform state rm`, and import it with "+
			importWith+".")
	}

	var fields Fields
	if req.RawState == nil || json.Unmarshal(req.RawState.JSON, &fields) != nil || fields == nil {
		fail("can't be read")
		return
	}
	if problem := reshape(fields); problem != "" {
		fail(problem)
		return
	}
	data, err := json.Marshal(fields)
	if err != nil {
		fail("can't be read")
		return
	}
	value, err := (&tfprotov6.RawState{JSON: data}).UnmarshalWithOpts(
		resp.State.Schema.Type().TerraformType(ctx),
		tfprotov6.UnmarshalOpts{ValueFromJSONOpts: tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true}},
	)
	if err != nil {
		fail("has an attribute of an unexpected type")
		return
	}
	resp.State.Raw = value
}

// String returns the string stored under name. ok is false when the key is
// missing, null, or not a string.
func (f Fields) String(name string) (value string, ok bool) {
	raw, present := f[name]
	if !present {
		return "", false
	}
	var s *string
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

// OptionalString returns the string stored under name, or "" when the key is
// missing or null. ok is false when the value is present but isn't a string.
func (f Fields) OptionalString(name string) (value string, ok bool) {
	raw, present := f[name]
	if !present || string(bytes.TrimSpace(raw)) == "null" {
		return "", true
	}
	if json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

// IsObject reports whether name holds a JSON object.
func (f Fields) IsObject(name string) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal(f[name], &obj) == nil && obj != nil
}

// Set stores value under name, as JSON null when value is nil.
func (f Fields) Set(name string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		data = []byte("null")
	}
	f[name] = data
}

// EmptyToNull rewrites the named string attributes from "" to null, because
// SDKv2 persists unset optional strings as "" and the Framework reads null.
func (f Fields) EmptyToNull(names ...string) {
	for _, name := range names {
		if v, ok := f.String(name); ok && v == "" {
			f[name] = json.RawMessage("null")
		}
	}
}
