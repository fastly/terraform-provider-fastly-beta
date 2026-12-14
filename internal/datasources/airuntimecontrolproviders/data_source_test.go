package airuntimecontrolproviders

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aiprovider "github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/provider"
)

func TestFlatten(t *testing.T) {
	state := Flatten([]aiprovider.Provider{
		{
			ID:             "anthropic",
			DisplayName:    "Anthropic",
			DefaultBaseURL: "https://api.anthropic.com",
			Models: []aiprovider.Model{
				{ID: "claude-sonnet-4-20250514", DisplayName: "Claude Sonnet 4", ProviderID: "anthropic"},
			},
		},
		{ID: "openai", DisplayName: "OpenAI", DefaultBaseURL: "https://api.openai.com"},
	})

	require.Len(t, state.Providers, 2)
	assert.Equal(t, types.Int64Value(2), state.Total)
	assert.Equal(t, []ModelModel{{
		ID:          types.StringValue("claude-sonnet-4-20250514"),
		DisplayName: types.StringValue("Claude Sonnet 4"),
		ProviderID:  types.StringValue("anthropic"),
	}}, state.Providers[0].Models)
	assert.NotNil(t, state.Providers[1].Models, "a provider without models must flatten to an empty list, not null")
	assert.Empty(t, state.Providers[1].Models)
}
