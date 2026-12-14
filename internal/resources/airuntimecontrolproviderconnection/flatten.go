package airuntimecontrolproviderconnection

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

// FlattenToModel maps an API provider connection to state. authentication is
// passed in rather than read from the API, which never returns credentials.
func FlattenToModel(ctx context.Context, pc *providerconnection.ProviderConnection, authentication types.Object) (Model, diag.Diagnostics) {
	models, diags := types.SetValueFrom(ctx, types.StringType, pc.Models)

	authType := pc.AuthType
	if authType == "" {
		authType = AuthTypeAPIKey
	}

	if authentication.IsUnknown() {
		authentication = types.ObjectNull(authenticationAttrTypes)
	}

	return Model{
		ID:             types.StringValue(pc.ID),
		Name:           types.StringValue(pc.Name),
		AuthType:       types.StringValue(authType),
		Models:         models,
		BaseURL:        stringOrNull(pc.BaseURL),
		Region:         stringOrNull(pc.Region),
		Authentication: authentication,
		SecretID:       types.StringValue(pc.SecretID),
		CreatedAt:      types.StringValue(pc.CreatedAt),
		UpdatedAt:      types.StringValue(pc.UpdatedAt),
	}, diags
}

func stringOrNull(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}
