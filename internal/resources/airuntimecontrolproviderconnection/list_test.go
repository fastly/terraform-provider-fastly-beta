package airuntimecontrolproviderconnection

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

// The list resource returns connections without credentials, which must
// still fit the resource schema.
func TestListResultFitsResourceSchema(t *testing.T) {
	ctx := context.Background()

	model, diags := FlattenToModel(ctx, &providerconnection.ProviderConnection{
		ID:       "pc-id",
		Name:     "bedrock",
		AuthType: AuthTypeAWSIAM,
		Models:   []string{"anthropic.claude-sonnet-4-20250514-v1:0"},
		Region:   "us-east-1",
		SecretID: "secret-id",
	}, types.ObjectNull(authenticationAttrTypes))
	require.False(t, diags.HasError(), diags)

	s := schema.Schema{Attributes: ResourceAttributes()}
	res := tfsdk.Resource{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, res.Set(ctx, &model).HasError())

	var got Model
	require.False(t, res.Get(ctx, &got).HasError())
	assert.Equal(t, types.StringValue("pc-id"), got.ID)
	assert.Equal(t, types.StringValue(AuthTypeAWSIAM), got.AuthType)
	assert.True(t, got.Authentication.IsNull())
}
