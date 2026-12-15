package aclentries

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

// NewLegacyResource registers the legacy schema for non-destructive removal.
func NewLegacyResource() resource.Resource {
	return legacystate.NewLegacyEntries("_compute_acl_entries", "fastly_acl_entries", legacySchema(), resource.StateUpgrader{StateUpgrader: upgradeUnmanagedEntries})
}

func upgradeUnmanagedEntries(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	if req.State == nil {
		resp.Diagnostics.AddError("Missing legacy ACL state", "Refresh the collection with the SDKv2 provider before migration.")
		return
	}
	var old legacyEntriesState
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !old.validIdentity() || old.Manage.IsNull() || old.Manage.IsUnknown() || old.Manage.ValueBool() ||
		old.Entries.IsNull() || old.Entries.IsUnknown() || len(old.Entries.Elements()) != 0 {
		resp.Diagnostics.AddError("Cannot forget Compute ACL entries",
			"Only refreshed SDKv2 state with matching ACL IDs, manage_entries = false and an empty entries map can be forgotten. "+
				"For manage_entries = true, move the collection to fastly_acl_entries instead. Do not change ownership to force migration.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &old)...)
}
