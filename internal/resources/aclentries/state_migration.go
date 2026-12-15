package aclentries

import (
	"context"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithMoveState = (*Resource)(nil)

type legacyEntriesState struct {
	ID      types.String `tfsdk:"id"`
	ACLID   types.String `tfsdk:"compute_acl_id"`
	Manage  types.Bool   `tfsdk:"manage_entries"`
	Entries types.Map    `tfsdk:"entries"`
}

func legacySchema() schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":             schema.StringAttribute{Computed: true},
		"compute_acl_id": schema.StringAttribute{Required: true},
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
		source     = "fastly_compute_acl_entries"
		target     = "fastly_acl_entries"
		importWith = "the ID `<acl_id>/entries` only if Terraform should manage every existing prefix. " +
			"Import adopts all remote prefixes. An apply can delete adopted prefixes missing from configuration. " +
			"Review the plan against the existing prefixes and actions before applying"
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
		resp.Diagnostics.AddError("Missing managed Compute ACL entries", "Refresh the managed entries with the SDKv2 provider and verify a clean plan before retrying the move.")
		return
	}
	if !old.validIdentity() {
		legacystate.AddMoveError(&resp.Diagnostics, source, "has an invalid ACL ID or a collection ID that does not match `compute_acl_id/entries`", target, importWith)
		return
	}
	for key, value := range old.Entries.Elements() {
		prefix, err := netip.ParsePrefix(key)
		action, ok := value.(types.String)
		if err != nil || prefix.Masked().String() != key || !ok || (action.ValueString() != "ALLOW" && action.ValueString() != "BLOCK") {
			legacystate.AddMoveError(&resp.Diagnostics, source, "contains an entry without a canonical CIDR or a known ALLOW or BLOCK action", target, importWith)
			return
		}
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, Model{ID: old.ID, ACLID: old.ACLID, Entries: old.Entries})...)
	legacystate.ComputeACLMove.Mark(ctx, resp)
}

func (old legacyEntriesState) validIdentity() bool {
	id := old.ACLID.ValueString()
	return id != "" && strings.TrimSpace(id) == id && !strings.Contains(id, "/") && old.ID.ValueString() == resourceID(id)
}

var _ resource.ResourceWithModifyPlan = (*Resource)(nil)

// ModifyPlan requires a state-only transition for the initial SDKv2 move.
func (*Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	legacystate.ComputeACLMove.CheckPlan(ctx, req, resp)
}
