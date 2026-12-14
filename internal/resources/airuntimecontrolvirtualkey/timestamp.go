package airuntimecontrolvirtualkey

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type rfc3339Validator struct{}

func (rfc3339Validator) Description(_ context.Context) string {
	return "must be an RFC 3339 timestamp"
}

func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (rfc3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid RFC 3339 timestamp",
			fmt.Sprintf("%s must be an RFC 3339 timestamp, e.g. 2026-08-05T17:13:36Z. Got %q.", req.Path, req.ConfigValue.ValueString()))
	}
}

// preferEquivalentTimestamp keeps prior when it denotes the same instant as
// remote, so an offset-based value in configuration doesn't conflict with the
// UTC value the API returns.
func preferEquivalentTimestamp(remote *string, prior types.String) types.String {
	if remote == nil || *remote == "" {
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() && sameInstant(prior.ValueString(), *remote) {
		return prior
	}
	return types.StringValue(*remote)
}

func sameInstant(a, b string) bool {
	ta, err := time.Parse(time.RFC3339Nano, a)
	if err != nil {
		return false
	}
	tb, err := time.Parse(time.RFC3339Nano, b)
	if err != nil {
		return false
	}
	return ta.Equal(tb)
}
