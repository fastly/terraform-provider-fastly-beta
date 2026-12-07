// Package importadopt tracks whether a collection resource was just imported,
// so its first Read adopts every remote member. Null collection state cannot
// carry this signal: an empty owned collection may also be null.
package importadopt

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

const privateKey = "adopt_remote_members"

// privateData is satisfied by the framework's resource private state.
type privateData interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// Mark records that the next Read should adopt every remote member.
func Mark(ctx context.Context, private privateData) diag.Diagnostics {
	return private.SetKey(ctx, privateKey, []byte(`true`))
}

// Consume reports whether Mark was called since the last Read, and clears the
// mark so later refreshes never widen ownership.
func Consume(ctx context.Context, req, resp privateData) (bool, diag.Diagnostics) {
	value, diags := req.GetKey(ctx, privateKey)
	if diags.HasError() || value == nil {
		return false, diags
	}
	diags.Append(resp.SetKey(ctx, privateKey, nil)...)
	return !diags.HasError(), diags
}
