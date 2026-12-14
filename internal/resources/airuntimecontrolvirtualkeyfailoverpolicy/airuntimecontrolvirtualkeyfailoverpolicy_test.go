package airuntimecontrolvirtualkeyfailoverpolicy

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

func TestBuildPutInputSendsWholePolicyInOrder(t *testing.T) {
	input := BuildPutInput("key-id", Model{
		Target: []TargetModel{
			{ProviderConnectionID: types.StringValue("primary")},
			{ProviderConnectionID: types.StringValue("fallback")},
		},
		TimeoutEnabled:        types.BoolValue(true),
		RateLimit429Enabled:   types.BoolValue(false),
		ServerError5xxEnabled: types.BoolValue(true),
	})

	body, err := json.Marshal(input)
	require.NoError(t, err)
	assert.Equal(t, "key-id", *input.KeyID)
	assert.JSONEq(t, `{
		"targets": [{"provider_connection_id": "primary"}, {"provider_connection_id": "fallback"}],
		"timeout_enabled": true,
		"rate_limit_429_enabled": false,
		"server_error_5xx_enabled": true
	}`, string(body))
}

func TestBuildResetInputClearsTargets(t *testing.T) {
	body, err := json.Marshal(BuildResetInput("key-id"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"timeout_enabled": true, "rate_limit_429_enabled": true, "server_error_5xx_enabled": true}`, string(body))
}

func TestFlattenToModel(t *testing.T) {
	model := FlattenToModel("key-id", &key.FailoverPolicy{
		Targets: []key.FailoverTarget{
			{ProviderConnectionID: "primary"},
			{ProviderConnectionID: "fallback"},
		},
		TimeoutEnabled:        true,
		RateLimit429Enabled:   false,
		ServerError5xxEnabled: true,
	})

	assert.Equal(t, types.StringValue("key-id"), model.ID)
	assert.Equal(t, types.StringValue("key-id"), model.KeyID)
	assert.Equal(t, []TargetModel{
		{ProviderConnectionID: types.StringValue("primary")},
		{ProviderConnectionID: types.StringValue("fallback")},
	}, model.Target)
	assert.Equal(t, types.BoolValue(false), model.RateLimit429Enabled)
}
