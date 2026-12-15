package servicedictionaryitems

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/fastly/go-fastly/v19/fastly"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var (
	_ resource.ResourceWithUpgradeState = (*Resource)(nil)
	_ resource.ResourceWithModifyPlan   = (*Resource)(nil)
)

// Both providers wrote v0. Only SDKv2 persisted manage_items (including its false default).
func (*Resource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	attrs := ResourceAttributes()
	delete(attrs, "legacy_manage_items")
	attrs["manage_items"] = schema.BoolAttribute{Optional: true}
	prior := schema.Schema{Attributes: attrs}
	return map[int64]resource.StateUpgrader{0: {PriorSchema: &prior, StateUpgrader: upgradeV0}}
}

func upgradeV0(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	var old struct {
		ID           types.String `tfsdk:"id"`
		ServiceID    types.String `tfsdk:"service_id"`
		DictionaryID types.String `tfsdk:"dictionary_id"`
		Manage       types.Bool   `tfsdk:"manage_items"`
		Items        types.Map    `tfsdk:"items"`
	}
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model := Model{ID: old.ID, ServiceID: old.ServiceID, DictionaryID: old.DictionaryID, Items: old.Items}
	if old.Manage.IsNull() {
		var fields map[string]json.RawMessage
		if req.RawState == nil || json.Unmarshal(req.RawState.JSON, &fields) != nil || fields == nil || fields["manage_items"] != nil {
			resp.Diagnostics.AddError("Unknown legacy dictionary ownership", "Refresh the original state before migrating dictionary items.")
			return
		}
		// Earlier Framework releases had no ownership switch. Preserve partial ownership.
		resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
		return
	}
	service, dict := old.ServiceID.ValueString(), old.DictionaryID.ValueString()
	if service == "" || dict == "" || strings.TrimSpace(service) != service || strings.TrimSpace(dict) != dict ||
		strings.Contains(service+dict, "/") || old.ID.ValueString() != resourceID(service, dict) ||
		old.Manage.IsUnknown() || old.Items.IsUnknown() || (old.Manage.ValueBool() && old.Items.IsNull()) {
		resp.Diagnostics.AddError("Incompatible legacy dictionary state", "Verify the service ID, dictionary ID, collection ID, ownership and refreshed item map with the SDKv2 provider.")
		return
	}
	if !old.Manage.ValueBool() && len(old.Items.Elements()) != 0 {
		resp.Diagnostics.AddError("Unrefreshed unmanaged dictionary items", "Persist a reviewed SDKv2 refresh-only plan so the unmanaged items map is empty before forgetting the collection.")
		return
	}
	// A null SDKv2 map with verified false ownership also represents no owned keys.
	if old.Items.IsNull() {
		model.Items = types.MapValueMust(types.StringType, nil)
	}
	if len(old.Items.Elements()) > fastly.MaximumDictionarySize {
		resp.Diagnostics.AddError("Invalid legacy dictionary items", "The managed map exceeds the dictionary item limit.")
		return
	}
	for key, item := range old.Items.Elements() {
		v, ok := item.(types.String)
		if key == "" || utf8.RuneCountInString(key) > maxItemKeyLength || !ok || v.IsNull() || v.IsUnknown() || utf8.RuneCountInString(v.ValueString()) > maxItemValueLength {
			resp.Diagnostics.AddError("Invalid legacy dictionary item", "Each managed item must have a valid key and a known string value within the target limits.")
			return
		}
	}
	model.LegacyOwnership = old.Manage
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (*Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// This is provider-owned evidence; native creates and updates always plan null.
	if !req.Plan.Raw.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("legacy_manage_items"), types.BoolNull())...)
	}
	if resp.Diagnostics.HasError() || req.State.Raw.IsNull() {
		return
	}
	var mode types.Bool
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("legacy_manage_items"), &mode)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !mode.IsNull() {
		resp.Diagnostics.AddError("Unverified dictionary items migration", "Unmanaged SDKv2 items require a removed block with destroy = false. For managed items, run a full plan with refresh enabled.")
		return
	}
	legacystate.DictionaryMove.CheckPlan(ctx, req, resp)
}
