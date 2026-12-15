package cdnaclentries

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

const (
	legacyType = "fastly_service_acl_entries"
	targetType = "fastly_service_cdn_acl_entries"
)

var (
	_ resource.ResourceWithMoveState  = (*Resource)(nil)
	_ resource.ResourceWithModifyPlan = (*Resource)(nil)
)

type legacyCollection struct {
	ID        types.String `tfsdk:"id"`
	ServiceID types.String `tfsdk:"service_id"`
	ACLID     types.String `tfsdk:"acl_id"`
	Manage    types.Bool   `tfsdk:"manage_entries"`
	Entry     types.Set    `tfsdk:"entry"`
}

type legacyEntry struct {
	ID      types.String `tfsdk:"id"`
	IP      types.String `tfsdk:"ip"`
	Subnet  types.String `tfsdk:"subnet"`
	Comment types.String `tfsdk:"comment"`
	Negated types.Bool   `tfsdk:"negated"`
}

func legacySchema() schema.Schema {
	entry := schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
		"id":      schema.StringAttribute{Computed: true},
		"ip":      schema.StringAttribute{Required: true},
		"subnet":  schema.StringAttribute{Optional: true},
		"comment": schema.StringAttribute{Optional: true},
		"negated": schema.BoolAttribute{Optional: true},
	}}
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true},
			"service_id":     schema.StringAttribute{Required: true},
			"acl_id":         schema.StringAttribute{Required: true},
			"manage_entries": schema.BoolAttribute{Optional: true},
		},
		Blocks: map[string]schema.Block{"entry": schema.SetNestedBlock{NestedObject: entry}},
	}
}

func validPart(id string) bool {
	return id != "" && strings.TrimSpace(id) == id && !strings.Contains(id, "/")
}

func (s legacyCollection) validIdentity() bool {
	svc, acl := s.ServiceID.ValueString(), s.ACLID.ValueString()
	return validPart(svc) && validPart(acl) && s.ID.ValueString() == svc+"/"+acl
}

// NewLegacyResource verifies SDKv2 state before Terraform can forget it.
func NewLegacyResource() resource.Resource {
	return legacystate.NewLegacyEntries("_service_acl_entries", targetType, legacySchema(), resource.StateUpgrader{StateUpgrader: upgradeUnmanaged})
}

func upgradeUnmanaged(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	if req.State == nil {
		resp.Diagnostics.AddError("Missing legacy CDN ACL entries state", "Refresh the SDKv2 state before retrying.")
		return
	}
	var old legacyCollection
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !old.validIdentity() || old.Manage.IsNull() || old.Manage.IsUnknown() || old.Manage.ValueBool() || old.Entry.IsNull() || old.Entry.IsUnknown() || len(old.Entry.Elements()) != 0 {
		resp.Diagnostics.AddError("Cannot forget CDN ACL entries", "Refresh the original SDKv2 configuration. Only a collection with matching service and ACL IDs, manage_entries = false and no entries in refreshed state can be forgotten.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &old)...)
}

func (*Resource) MoveState(context.Context) []resource.StateMover {
	prior := legacySchema()
	return []resource.StateMover{{SourceSchema: &prior, StateMover: moveManaged}}
}

func moveManaged(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if !legacystate.AcceptMove(req, legacyType, targetType, "the service ID and ACL ID only after reviewing ownership of every entry", &resp.Diagnostics) {
		return
	}
	var old legacyCollection
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !old.validIdentity() || !old.Manage.ValueBool() || old.Entry.IsNull() || old.Entry.IsUnknown() {
		resp.Diagnostics.AddError("Unverified managed CDN ACL entries", "Refresh the legacy managed collection. The service ID, ACL ID and collection identity must agree.")
		return
	}
	var entries []legacyEntry
	resp.Diagnostics.Append(old.Entry.ElementsAs(ctx, &entries, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	converted := make([]EntryModel, 0, len(entries))
	ids, keys := map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		bits, specified, err := legacystate.CDNACLSubnet(e.IP.ValueString(), e.Subnet.ValueString())
		if err != nil || !validPart(e.ID.ValueString()) || e.Subnet.IsUnknown() || e.Comment.IsUnknown() || e.Negated.IsUnknown() {
			resp.Diagnostics.AddError("Invalid legacy CDN ACL entry", "Each refreshed entry needs an ID, a valid IP and known settings compatible with its IP address.")
			return
		}
		entry := EntryModel{ID: e.ID, IP: e.IP, Comment: e.Comment, Negated: types.BoolValue(e.Negated.ValueBool())}
		if e.Comment.ValueString() == "" {
			entry.Comment = types.StringNull()
		}
		if specified {
			entry.Subnet = types.Int64Value(bits)
		}
		key := entryIdentityKey(entry)
		if ids[e.ID.ValueString()] || keys[key] {
			resp.Diagnostics.AddError("Ambiguous legacy CDN ACL entries", "Entry IDs and IP/subnet identities must each be unique.")
			return
		}
		ids[e.ID.ValueString()], keys[key] = true, true
		converted = append(converted, entry)
	}
	set, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: entryAttrTypes}, converted)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, Model{ID: old.ID, ServiceID: old.ServiceID, ACLID: old.ACLID, Entry: set})...)
	legacystate.CDNACLMove.Mark(ctx, resp)
}

func (*Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	legacystate.CDNACLMove.CheckPlan(ctx, req, resp)
}
