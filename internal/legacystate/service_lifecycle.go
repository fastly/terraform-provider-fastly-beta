package legacystate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CheckAutoLifecycle verifies the persisted SDKv2 lifecycle before a service
// moves to an automatically activated version. Null retains SDKv2 defaults.
func CheckAutoLifecycle(ctx context.Context, state *tfsdk.State, explicit string) diag.Diagnostics {
	var activate, stage types.Bool
	diags := state.GetAttribute(ctx, path.Root("activate"), &activate)
	diags.Append(state.GetAttribute(ctx, path.Root("stage"), &stage)...)
	if diags.HasError() {
		return diags
	}
	if activate.IsUnknown() || stage.IsUnknown() {
		diags.AddError("Unknown legacy service lifecycle", "Verify activation and staging with the SDKv2 provider before moving this service.")
		return diags
	}
	if !activate.IsNull() && !activate.ValueBool() {
		diags.AddError("Unsupported legacy lifecycle setting: activate = false",
			"The automatic service activates managed changes. To retain manual activation, migrate manually to the explicit "+explicit+" resource family.")
	}
	if stage.ValueBool() {
		diags.AddError("Unsupported legacy lifecycle setting: stage = true",
			"The automatic service cannot stage versions. To retain staging, migrate manually to the explicit "+explicit+" resource family.")
	}
	return diags
}
