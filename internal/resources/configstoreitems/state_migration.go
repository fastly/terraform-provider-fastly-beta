package configstoreitems

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithMoveState = (*Resource)(nil)

type legacyEntriesState struct {
	ID      types.String `tfsdk:"id"`
	StoreID types.String `tfsdk:"store_id"`
	Manage  types.Bool   `tfsdk:"manage_entries"`
	Entries types.Map    `tfsdk:"entries"`
}

func legacySchema() schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":             schema.StringAttribute{Computed: true},
		"store_id":       schema.StringAttribute{Required: true},
		"manage_entries": schema.BoolAttribute{Optional: true},
		"entries":        schema.MapAttribute{Required: true, ElementType: types.StringType},
	}}
}

// MoveState translates a managed SDKv2 collection without invoking import adoption.
func (r *Resource) MoveState(context.Context) []resource.StateMover {
	prior := legacySchema()
	return []resource.StateMover{{
		SourceSchema: &prior,
		StateMover:   moveManagedEntries,
	}}
}

func moveManagedEntries(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	const (
		source     = "fastly_configstore_entries"
		target     = "fastly_configstore_items"
		importWith = "the ID `<store_id>/items` only if Terraform should adopt every existing key. Review which keys to keep before applying"
	)
	if !legacystate.AcceptMove(req, source, target, importWith, &resp.Diagnostics) {
		return
	}
	var old legacyEntriesState
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !old.Manage.ValueBool() {
		legacystate.AddMoveError(&resp.Diagnostics, source, "does not record `manage_entries = true`", target, importWith)
		return
	}
	if old.Entries.IsNull() || old.Entries.IsUnknown() {
		resp.Diagnostics.AddError("Missing managed Config Store entries", "Refresh the managed entries with the SDKv2 provider and verify a clean plan before retrying the move.")
		return
	}
	if !old.validIdentity() {
		resp.Diagnostics.AddError("Cannot migrate "+source,
			"The store ID is invalid or the collection ID does not match `<store_id>/entries`. "+
				"Verify the store ID independently in Fastly and back up the Terraform state. "+
				"For manual recovery, use `terraform state list` to find the exact legacy entries address and `terraform state rm` to forget that address. "+
				"If Terraform should manage the collection, import `"+target+"` with "+importWith+".")
		return
	}
	for key, value := range old.Entries.Elements() {
		item, ok := value.(types.String)
		if key == "" || utf8.RuneCountInString(key) > maxItemKeyLength || !ok || item.IsNull() || item.IsUnknown() || utf8.RuneCountInString(item.ValueString()) > maxItemValueLength {
			resp.Diagnostics.AddError("Invalid managed Config Store entry", "Each item must have a valid key and a known string value within the target provider limits.")
			return
		}
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, Model{ID: types.StringValue(resourceID(old.StoreID.ValueString())), StoreID: old.StoreID, Items: old.Entries})...)
	legacystate.ConfigStoreMove.Mark(ctx, resp)
}

func (old legacyEntriesState) validIdentity() bool {
	id := old.StoreID.ValueString()
	return id != "" && strings.TrimSpace(id) == id && !strings.Contains(id, "/") && old.ID.ValueString() == id+"/entries"
}

var _ resource.ResourceWithModifyPlan = (*Resource)(nil)

// ModifyPlan requires a state-only transition for the initial SDKv2 move.
func (*Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	legacystate.ConfigStoreMove.CheckPlan(ctx, req, resp)
}
