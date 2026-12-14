package airuntimecontrolvirtualkey

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

// The list resource returns keys without an access token, which must still
// fit the resource schema.
func TestListResultFitsResourceSchema(t *testing.T) {
	ctx := context.Background()

	model := FlattenToModel(&key.VirtualKeyListItem{
		ID:        "key-id",
		Name:      "key",
		Provider:  "Anthropic",
		Type:      "virtual_key",
		ExpiresAt: new("2027-01-01T00:00:00Z"),
		RPMLimit:  new(60),
	}, Model{Authentication: types.ObjectNull(authenticationAttrTypes)})

	s := schema.Schema{Attributes: ResourceAttributes()}
	res := tfsdk.Resource{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, res.Set(ctx, &model).HasError())

	var got Model
	require.False(t, res.Get(ctx, &got).HasError())
	assert.Equal(t, types.StringValue("key-id"), got.ID)
	assert.Equal(t, types.StringValue("2027-01-01T00:00:00Z"), got.ExpiresAt)
	assert.True(t, got.Authentication.IsNull())
}
