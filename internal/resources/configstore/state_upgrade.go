package configstore

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithUpgradeState = (*Resource)(nil)

// SDKv2 stored force_destroy even when omitted from HCL. Earlier Framework
// releases used the same version number but did not store that attribute.
func (*Resource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	prior := schema.Schema{Attributes: ResourceAttributes()}
	prior.Attributes["force_destroy"] = schema.BoolAttribute{Optional: true}
	return map[int64]resource.StateUpgrader{0: {PriorSchema: &prior, StateUpgrader: upgradeV0}}
}

func upgradeV0(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	var state Model
	var force types.Bool
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &state.ID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("name"), &state.Name)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("force_destroy"), &force)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if force.IsUnknown() || force.ValueBool() {
		resp.Diagnostics.AddError("Unsupported Config Store deletion policy", "The legacy store has an unverified or enabled force_destroy setting. Review its deletion policy with the SDKv2 provider and persist a compatible state before migrating.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
