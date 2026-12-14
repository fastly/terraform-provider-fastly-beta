package servicecdnauto

import (
	"context"
	"strings"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cdnacl"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/dictionary"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const verifyMovedContainersKey = "verify_moved_cdn_containers"

// SDKv2 and CDN Auto share the nested fields, but the source collections are
// sets. Carry the IDs and configuration-only deletion guards in the same name
// order as the rewritten HCL. No ACL entries or dictionary items are read here.
func moveLegacyCDNContainers(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	var acls []cdnacl.NestedModel
	var dictionaries []dictionary.NestedModel
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("acl"), &acls)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("dictionary"), &dictionaries)...)
	if resp.Diagnostics.HasError() || (len(acls) == 0 && len(dictionaries) == 0) {
		return
	}

	invalid := func(kind string) {
		resp.Diagnostics.AddError("Invalid legacy "+kind+" state",
			"Each "+kind+" needs a unique name and ID and known settings. Refresh with the SDKv2 provider and review the plan before retrying the service move.")
	}
	names, ids := make(map[string]bool), make(map[string]bool)
	unique := func(name, id types.String) bool {
		n, key := name.ValueString(), id.ValueString()
		if strings.TrimSpace(n) == "" || strings.TrimSpace(key) == "" || names[n] || ids[key] {
			return false
		}
		names[n], ids[key] = true, true
		return true
	}
	// Both SDKv2 settings default to false. Unknowns must not be defaulted.
	for i := range acls {
		a := &acls[i]
		if !unique(a.Name, a.ACLID) || a.ForceDestroy.IsUnknown() {
			invalid("ACL")
			return
		}
		a.ForceDestroy = types.BoolValue(a.ForceDestroy.ValueBool())
	}
	// ACLs and dictionaries have independent namespaces.
	clear(names)
	clear(ids)
	for i := range dictionaries {
		d := &dictionaries[i]
		if !unique(d.Name, d.DictionaryID) || d.ForceDestroy.IsUnknown() || d.WriteOnly.IsUnknown() {
			invalid("dictionary")
			return
		}
		d.ForceDestroy = types.BoolValue(d.ForceDestroy.ValueBool())
		d.WriteOnly = types.BoolValue(d.WriteOnly.ValueBool())
	}

	if len(acls) != 0 {
		resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("acl"), cdnacl.MatchOrder(acls, nil))...)
	}
	if len(dictionaries) != 0 {
		resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("dictionary"), dictionary.MatchOrder(dictionaries, nil))...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.TargetPrivate == nil {
		resp.Diagnostics.AddError("Missing CDN container migration data", "Cannot mark the moved ACLs and dictionaries for verification.")
		return
	}
	resp.Diagnostics.Append(resp.TargetPrivate.SetKey(ctx, verifyMovedContainersKey, []byte("true"))...)
}

// ModifyPlan blocks the initial move until Read verifies the remote containers.
func (*Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	pending, diags := req.Private.GetKey(ctx, verifyMovedContainersKey)
	resp.Diagnostics.Append(diags...)
	if len(pending) != 0 {
		resp.Diagnostics.AddError("CDN container migration requires refresh",
			"Run a new Terraform plan with refresh enabled so the provider can verify the moved ACLs and dictionaries before applying changes.")
	}
}
