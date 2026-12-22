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
// SDKv2 provider under the same type name, stores credentials at the top level.
const currentSchemaVersion = int64(1)

// legacyModel covers both legacy shapes: before 10.6.0 only api-key
// connections existed, so the auth fields are null in older state.
type legacyModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	AuthType            types.String `tfsdk:"auth_type"`
	APIKey              types.String `tfsdk:"api_key"`
	BaseURL             types.String `tfsdk:"base_url"`
	Region              types.String `tfsdk:"region"`
	CustomerRoleARN     types.String `tfsdk:"customer_role_arn"`
	PoolID              types.String `tfsdk:"pool_id"`
	WorkloadProviderID  types.String `tfsdk:"workload_provider_id"`
	ServiceAccountEmail types.String `tfsdk:"service_account_email"`
	ProjectID           types.String `tfsdk:"project_id"`
	ProjectNumber       types.String `tfsdk:"project_number"`
	Models              types.Set    `tfsdk:"models"`
	SecretID            types.String `tfsdk:"secret_id"`
	CreatedAt           types.String `tfsdk:"created_at"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
}

func legacySchema() schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                    schema.StringAttribute{Computed: true},
			"name":                  schema.StringAttribute{Computed: true},
			"auth_type":             schema.StringAttribute{Computed: true},
			"api_key":               schema.StringAttribute{Computed: true, Sensitive: true},
			"base_url":              schema.StringAttribute{Computed: true},
			"region":                schema.StringAttribute{Computed: true},
			"customer_role_arn":     schema.StringAttribute{Computed: true},
			"pool_id":               schema.StringAttribute{Computed: true},
			"workload_provider_id":  schema.StringAttribute{Computed: true},
			"service_account_email": schema.StringAttribute{Computed: true},
			"project_id":            schema.StringAttribute{Computed: true},
			"project_number":        schema.StringAttribute{Computed: true},
			"models":                schema.SetAttribute{Computed: true, ElementType: types.StringType},
			"secret_id":             schema.StringAttribute{Computed: true},
			"created_at":            schema.StringAttribute{Computed: true},
			"updated_at":            schema.StringAttribute{Computed: true},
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

// upgradeLegacyModel moves the credential fields into the authentication
// block. A missing auth_type means api-key, the only kind of connection that
// existed before 10.6.0.
func upgradeLegacyModel(legacy legacyModel) Model {
	authType := emptyToNull(legacy.AuthType)
	if authType.IsNull() {
		authType = types.StringValue(AuthTypeAPIKey)
	}

	credentials := map[string]attr.Value{
		"api_key":               emptyToNull(legacy.APIKey),
		"customer_role_arn":     emptyToNull(legacy.CustomerRoleARN),
		"pool_id":               emptyToNull(legacy.PoolID),
		"workload_provider_id":  emptyToNull(legacy.WorkloadProviderID),
		"service_account_email": emptyToNull(legacy.ServiceAccountEmail),
		"project_id":            emptyToNull(legacy.ProjectID),
		"project_number":        emptyToNull(legacy.ProjectNumber),
	}

	auth := types.ObjectNull(authenticationAttrTypes)
	for _, v := range credentials {
		if !v.IsNull() {
			auth = types.ObjectValueMust(authenticationAttrTypes, credentials)
			break
		}
	}

	return Model{
		ID:             legacy.ID,
		Name:           legacy.Name,
		AuthType:       authType,
		Models:         legacy.Models,
		BaseURL:        emptyToNull(legacy.BaseURL),
		Region:         emptyToNull(legacy.Region),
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
