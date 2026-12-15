package airuntimecontrolvirtualkey

import (
	"context"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores access_token at the top
// level and stores unset limits as 0. Without an upgrade the access token,
// which can't be retrieved again, would be dropped.
const currentSchemaVersion = int64(1)

type legacyModel struct {
	ID                  types.String `tfsdk:"id"`
	AccessToken         types.String `tfsdk:"access_token"`
	CreatedAt           types.String `tfsdk:"created_at"`
	CreatedBy           types.String `tfsdk:"created_by"`
	ExpiresAt           types.String `tfsdk:"expires_at"`
	LastUsedAt          types.String `tfsdk:"last_used_at"`
	Model               types.String `tfsdk:"model"`
	Name                types.String `tfsdk:"name"`
	ProviderName        types.String `tfsdk:"provider_name"`
	RPMLimit            types.Int64  `tfsdk:"rpm_limit"`
	SecurityAction      types.String `tfsdk:"security_action"`
	SecurityEnabled     types.Bool   `tfsdk:"security_enabled"`
	SpendLimitEnabled   types.Bool   `tfsdk:"spend_limit_enabled"`
	SpendLimitEnabledOn types.String `tfsdk:"spend_limit_enabled_on"`
	TPMLimit            types.Int64  `tfsdk:"tpm_limit"`
	Type                types.String `tfsdk:"type"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
	UserID              types.String `tfsdk:"user_id"`
}

func legacySchema() schema.Schema {
	str := func() schema.StringAttribute { return schema.StringAttribute{Computed: true} }
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":                     str(),
			"access_token":           schema.StringAttribute{Computed: true, Sensitive: true},
			"created_at":             str(),
			"created_by":             str(),
			"expires_at":             str(),
			"last_used_at":           str(),
			"model":                  str(),
			"name":                   str(),
			"provider_name":          str(),
			"rpm_limit":              schema.Int64Attribute{Computed: true},
			"security_action":        str(),
			"security_enabled":       schema.BoolAttribute{Computed: true},
			"spend_limit_enabled":    schema.BoolAttribute{Computed: true},
			"spend_limit_enabled_on": str(),
			"tpm_limit":              schema.Int64Attribute{Computed: true},
			"type":                   str(),
			"updated_at":             str(),
			"user_id":                str(),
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
			"Unable to migrate legacy AI Runtime Control virtual key state",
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
			"Unable to migrate legacy AI Runtime Control virtual key state",
			"The saved state has no virtual key ID. Remove the resource with `terraform state rm`, then import it by ID.",
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, upgradeLegacyModel(legacy))...)
}

// upgradeLegacyModel moves access_token into the authentication block and
// drops model, which is no longer supported.
func upgradeLegacyModel(legacy legacyModel) Model {
	auth := types.ObjectNull(authenticationAttrTypes)
	if legacystate.HasValue(legacy.AccessToken) {
		auth = NewAuthenticationObject(legacy.AccessToken.ValueString())
	}

	spendLimitEnabled := legacy.SpendLimitEnabled
	if spendLimitEnabled.IsNull() {
		spendLimitEnabled = types.BoolValue(false)
	}

	return Model{
		ID:                  legacy.ID,
		Name:                legacy.Name,
		ProviderName:        legacy.ProviderName,
		ExpiresAt:           emptyToNull(legacy.ExpiresAt),
		SecurityEnabled:     legacy.SecurityEnabled,
		SecurityAction:      emptyToNull(legacy.SecurityAction),
		RPMLimit:            zeroToNull(legacy.RPMLimit),
		TPMLimit:            zeroToNull(legacy.TPMLimit),
		SpendLimitEnabled:   spendLimitEnabled,
		SpendLimitEnabledOn: emptyToNull(legacy.SpendLimitEnabledOn),
		Authentication:      auth,
		Type:                legacy.Type,
		CreatedAt:           legacy.CreatedAt,
		CreatedBy:           legacy.CreatedBy,
		UpdatedAt:           legacy.UpdatedAt,
		LastUsedAt:          emptyToNull(legacy.LastUsedAt),
		UserID:              legacy.UserID,
	}
}

func emptyToNull(v types.String) types.String {
	if !v.IsNull() && v.ValueString() == "" {
		return types.StringNull()
	}
	return v
}

func zeroToNull(v types.Int64) types.Int64 {
	if !v.IsNull() && v.ValueInt64() == 0 {
		return types.Int64Null()
	}
	return v
}
