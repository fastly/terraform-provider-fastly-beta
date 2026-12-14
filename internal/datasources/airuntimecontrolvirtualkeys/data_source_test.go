package airuntimecontrolvirtualkeys

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

func TestBuildListInput(t *testing.T) {
	input := BuildListInput(DataSourceModel{
		IncludeDeleted: types.BoolValue(true),
		ProviderName:   types.StringValue("Anthropic"),
		Search:         types.StringNull(),
	})

	require.NotNil(t, input.IncludeDeleted)
	assert.True(t, *input.IncludeDeleted)
	assert.Equal(t, "Anthropic", *input.Provider)
	assert.Nil(t, input.Search)
	assert.Nil(t, input.Model)
}

func TestFlatten(t *testing.T) {
	keys, id := Flatten([]key.VirtualKeyListItem{
		{
			ID:              "key-1",
			Name:            "first",
			Provider:        "Anthropic",
			RPMLimit:        new(60),
			SecurityEnabled: new(true),
			ExpiresAt:       new("2026-08-05T17:13:36Z"),
		},
		{ID: "key-2", Name: "second", Provider: "OpenAI"},
	})

	require.Len(t, keys, 2)
	assert.False(t, id.IsNull())
	assert.Equal(t, types.Int64Value(60), keys[0].RPMLimit)
	assert.Equal(t, types.BoolValue(true), keys[0].SecurityEnabled)
	assert.Equal(t, types.StringValue("2026-08-05T17:13:36Z"), keys[0].ExpiresAt)
	assert.True(t, keys[1].RPMLimit.IsNull())
	assert.True(t, keys[1].SecurityEnabled.IsNull())
	assert.True(t, keys[1].ExpiresAt.IsNull())
	assert.True(t, keys[1].DeletedAt.IsNull())
}
