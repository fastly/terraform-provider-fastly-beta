package airuntimecontrolproviderconnections

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

func TestFlatten(t *testing.T) {
	state := Flatten([]providerconnection.ProviderConnection{
		{
			ID:       "pc-1",
			Name:     "openai",
			AuthType: "api-key",
			Models:   []string{"gpt-4o-mini", "gpt-4o"},
			BaseURL:  "https://api.openai.com",
			SecretID: "secret-1",
		},
		{
			ID:       "pc-2",
			Name:     "bedrock",
			AuthType: "aws-iam",
			Models:   []string{"anthropic.claude-sonnet-4"},
			Region:   "us-east-1",
		},
	})

	require.Len(t, state.ProviderConnections, 2)
	assert.Equal(t, types.Int64Value(2), state.Total)

	apiKey := state.ProviderConnections[0]
	assert.Equal(t, []types.String{types.StringValue("gpt-4o"), types.StringValue("gpt-4o-mini")}, apiKey.Models)
	assert.Equal(t, types.StringValue("https://api.openai.com"), apiKey.BaseURL)
	assert.True(t, apiKey.Region.IsNull())

	iam := state.ProviderConnections[1]
	assert.Equal(t, types.StringValue("aws-iam"), iam.AuthType)
	assert.True(t, iam.BaseURL.IsNull())
	assert.Equal(t, types.StringValue("us-east-1"), iam.Region)
}
