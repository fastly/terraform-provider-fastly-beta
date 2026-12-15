package legacystate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// legacyResource supplies the schema Terraform needs to plan a removed block.
// Managed moves still go directly to Resource.MoveState. Terraform can skip
// Read for forget actions, so reject unsafe SDKv2 state during its v0 upgrade.
type legacyResource struct {
	suffix, target string
	prior          schema.Schema
	upgrade        resource.StateUpgrader
}

var (
	_ resource.ResourceWithUpgradeState   = (*legacyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*legacyResource)(nil)
)

// NewLegacyEntries registers the SDKv2 schema exclusively for migration.
func NewLegacyEntries(suffix, target string, prior schema.Schema, upgrade resource.StateUpgrader) resource.Resource {
	return &legacyResource{suffix: suffix, target: target, prior: prior, upgrade: upgrade}
}

func (r *legacyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.suffix
}

func (r *legacyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.prior
	resp.Schema.Version = 1
	resp.Schema.Description = "Migration only. Use " + r.target + " for managed members."
}

func (r *legacyResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	upgrader := r.upgrade
	upgrader.PriorSchema = &r.prior
	return map[int64]resource.StateUpgrader{
		0: upgrader,
	}
}

// The legacy address must never be configured or used for remote operations.
func (r *legacyResource) unsupportedLegacyOperation(d *diag.Diagnostics) {
	d.AddError("Migration-only collection",
		"Use fastly-tf-migrate with the SDKv2 configuration. Move managed entries to "+r.target+" or use a removed block with destroy = false for verified unmanaged entries.")
}

func (r *legacyResource) ValidateConfig(_ context.Context, _ resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	r.unsupportedLegacyOperation(&resp.Diagnostics)
}

func (r *legacyResource) Create(_ context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
	r.unsupportedLegacyOperation(&resp.Diagnostics)
}

func (r *legacyResource) Read(_ context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	r.unsupportedLegacyOperation(&resp.Diagnostics)
}

func (r *legacyResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.unsupportedLegacyOperation(&resp.Diagnostics)
}

func (r *legacyResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.unsupportedLegacyOperation(&resp.Diagnostics)
}
