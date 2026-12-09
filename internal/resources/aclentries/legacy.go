package aclentries

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// legacyResource supplies the schema Terraform needs to plan a removed block.
// Managed moves still go directly to Resource.MoveState. Terraform can skip
// Read for forget actions, so reject unsafe SDKv2 state during its v0 upgrade.
type legacyResource struct{}

var (
	_ resource.ResourceWithUpgradeState   = (*legacyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*legacyResource)(nil)
)

// NewLegacyResource registers the SDKv2 schema exclusively for migration.
func NewLegacyResource() resource.Resource {
	return &legacyResource{}
}

func (*legacyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_compute_acl_entries"
}

func (*legacyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = legacySchema()
	resp.Schema.Version = 1
	resp.Schema.Description = "Migration only. Use fastly_acl_entries for managed prefixes."
}

func (*legacyResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	prior := legacySchema()
	return map[int64]resource.StateUpgrader{
		0: {PriorSchema: &prior, StateUpgrader: upgradeUnmanagedEntries},
	}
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

// The legacy address must never be configured or used for remote operations.
func unsupportedLegacyOperation(d *diag.Diagnostics) {
	d.AddError("Migration-only Compute ACL entries",
		"Use fastly-tf-migrate with the SDKv2 configuration. Move managed entries to fastly_acl_entries or use a removed block with destroy = false for verified unmanaged entries.")
}

func (*legacyResource) ValidateConfig(_ context.Context, _ resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	unsupportedLegacyOperation(&resp.Diagnostics)
}

func (*legacyResource) Create(_ context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
	unsupportedLegacyOperation(&resp.Diagnostics)
}

func (*legacyResource) Read(_ context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	unsupportedLegacyOperation(&resp.Diagnostics)
}

func (*legacyResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	unsupportedLegacyOperation(&resp.Diagnostics)
}

func (*legacyResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	unsupportedLegacyOperation(&resp.Diagnostics)
}
