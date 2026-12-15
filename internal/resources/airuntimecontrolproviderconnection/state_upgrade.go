package airuntimecontrolproviderconnection

import (
	"context"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores api_key at the top level.
const currentSchemaVersion = int64(1)

type legacyModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	APIKey    types.String `tfsdk:"api_key"`
	BaseURL   types.String `tfsdk:"base_url"`
	Models    types.Set    `tfsdk:"models"`
	SecretID  types.String `tfsdk:"secret_id"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

func legacySchema() schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true},
			"name":       schema.StringAttribute{Computed: true},
			"api_key":    schema.StringAttribute{Computed: true, Sensitive: true},
			"base_url":   schema.StringAttribute{Computed: true},
			"models":     schema.SetAttribute{Computed: true, ElementType: types.StringType},
			"secret_id":  schema.StringAttribute{Computed: true},
			"created_at": schema.StringAttribute{Computed: true},
			"updated_at": schema.StringAttribute{Computed: true},
		},
	}
}

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	prior := legacySchema()
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema:   &prior,
			StateUpgrader: upgradeLegacyState,
		},
	}
}

func upgradeLegacyState(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	if req.State == nil {
		resp.Diagnostics.AddError(
			"Unable to migrate legacy AI Runtime Control provider connection state",
			"The saved state couldn't be read. Remove the resource with `terraform state rm`, then import it by ID.",
		)
		return
	}

	var legacy legacyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &legacy)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !legacystate.HasValue(legacy.ID) {
		resp.Diagnostics.AddError(
			"Unable to migrate legacy AI Runtime Control provider connection state",
			"The saved state has no provider connection ID. Remove the resource with `terraform state rm`, then import it by ID.",
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, upgradeLegacyModel(legacy))...)
}

// upgradeLegacyModel moves api_key into the authentication block. The legacy
// provider only supported api-key connections.
func upgradeLegacyModel(legacy legacyModel) Model {
	auth := types.ObjectNull(authenticationAttrTypes)
	if legacystate.HasValue(legacy.APIKey) {
		auth = types.ObjectValueMust(authenticationAttrTypes, map[string]attr.Value{
			"api_key":               legacy.APIKey,
			"customer_role_arn":     types.StringNull(),
			"pool_id":               types.StringNull(),
			"workload_provider_id":  types.StringNull(),
			"service_account_email": types.StringNull(),
			"project_id":            types.StringNull(),
			"project_number":        types.StringNull(),
		})
	}

	return Model{
		ID:             legacy.ID,
		Name:           legacy.Name,
		AuthType:       types.StringValue(AuthTypeAPIKey),
		Models:         legacy.Models,
		BaseURL:        emptyToNull(legacy.BaseURL),
		Region:         types.StringNull(),
		Authentication: auth,
		SecretID:       legacy.SecretID,
		CreatedAt:      legacy.CreatedAt,
		UpdatedAt:      legacy.UpdatedAt,
	}
}

func emptyToNull(v types.String) types.String {
	if !v.IsNull() && v.ValueString() == "" {
		return types.StringNull()
	}
	return v
}
