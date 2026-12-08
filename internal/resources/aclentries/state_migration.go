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

// MoveState translates a managed SDKv2 collection without invoking import adoption.
func (r *Resource) MoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{
		SourceSchema: &schema.Schema{Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true},
			"compute_acl_id": schema.StringAttribute{Required: true},
			"manage_entries": schema.BoolAttribute{Optional: true},
			"entries":        schema.MapAttribute{Required: true, ElementType: types.StringType},
		}},
		StateMover: moveManagedEntries,
	}}
}

func moveManagedEntries(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	const source = "fastly_compute_acl_entries"
	if req.SourceProviderAddress != legacystate.ProviderAddress || req.SourceTypeName != source {
		return
	}
	if req.SourceSchemaVersion != 0 || req.SourceState == nil {
		resp.Diagnostics.AddError("Unsupported Compute ACL entries state", "A readable SDKv2 schema version 0 collection is required.")
		return
	}
	var old struct {
		ID      types.String `tfsdk:"id"`
		ACLID   types.String `tfsdk:"compute_acl_id"`
		Manage  types.Bool   `tfsdk:"manage_entries"`
		Entries types.Map    `tfsdk:"entries"`
	}
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !old.Manage.ValueBool() || old.Entries.IsNull() || old.Entries.IsUnknown() {
		resp.Diagnostics.AddError("Unverified Compute ACL ownership", "Refresh with the SDKv2 provider and verify explicit manage_entries = true and a clean plan before moving the collection.")
		return
	}
	id := old.ACLID.ValueString()
	if strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id || strings.Contains(id, "/") || old.ID.ValueString() != resourceID(id) {
		resp.Diagnostics.AddError("Inconsistent Compute ACL identity", "The entries resource ID must equal compute_acl_id followed by /entries.")
		return
	}
	for key, value := range old.Entries.Elements() {
		prefix, err := netip.ParsePrefix(key)
		action, ok := value.(types.String)
		if err != nil || prefix.Masked().String() != key || !ok || (action.ValueString() != "ALLOW" && action.ValueString() != "BLOCK") {
			resp.Diagnostics.AddError("Invalid Compute ACL entry", "Every owned entry must have a canonical CIDR and a known ALLOW or BLOCK action.")
			return
		}
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, Model{ID: old.ID, ACLID: old.ACLID, Entries: old.Entries})...)
}
