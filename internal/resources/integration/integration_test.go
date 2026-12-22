package integration

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly"
)

func mustMap(t *testing.T, kv ...string) types.Map {
	t.Helper()
	require.Zero(t, len(kv)%2, "mustMap requires an even number of arguments")

	elements := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		elements[kv[i]] = kv[i+1]
	}
	m, diags := types.MapValueFrom(context.Background(), types.StringType, elements)
	require.False(t, diags.HasError())
	return m
}

func TestBuildCreateInput(t *testing.T) {
	plan := Model{
		Name:           types.StringValue("my integration"),
		Description:    types.StringValue("my description"),
		Type:           types.StringValue(fastly.IntegrationTypeDatadog),
		Config:         mustMap(t, "site", "datadoghq.eu"),
		Authentication: mustMap(t, "apikey", "abc123"),
	}

	input, diags := BuildCreateInput(context.Background(), plan)
	require.False(t, diags.HasError())

	assert.Equal(t, "my integration", fastly.ToValue(input.Name))
	assert.Equal(t, "my description", fastly.ToValue(input.Description))
	assert.Equal(t, fastly.IntegrationTypeDatadog, fastly.ToValue(input.Type))
	assert.Equal(t, map[string]string{"apikey": "abc123", "site": "datadoghq.eu"}, input.Config)
}

func TestBuildCreateInput_duplicateKeyAcrossConfigAndAuthenticationErrors(t *testing.T) {
	plan := Model{
		Name:           types.StringValue("my integration"),
		Type:           types.StringValue(fastly.IntegrationTypeDatadog),
		Config:         mustMap(t, "apikey", "from-config"),
		Authentication: mustMap(t, "apikey", "from-auth"),
	}

	_, diags := BuildCreateInput(context.Background(), plan)
	assert.True(t, diags.HasError())
}

func TestBuildCreateInput_defaultsUnsetDescriptionToEmpty(t *testing.T) {
	plan := Model{
		Name:           types.StringValue("my integration"),
		Type:           types.StringValue(typeWebhook),
		Authentication: mustMap(t, "webhook", "https://example.com/webhook"),
	}

	input, diags := BuildCreateInput(context.Background(), plan)
	require.False(t, diags.HasError())

	require.NotNil(t, input.Description)
	assert.Equal(t, "", fastly.ToValue(input.Description))
}

func TestBuildUpdateInput_clearsUnsetDescription(t *testing.T) {
	plan := Model{
		Name:           types.StringValue("my integration"),
		Type:           types.StringValue(typeWebhook),
		Authentication: mustMap(t, "webhook", "https://example.com/webhook"),
	}

	input, diags := BuildUpdateInput(context.Background(), "int-id", plan)
	require.False(t, diags.HasError())

	require.NotNil(t, input.Description)
	assert.Equal(t, "", fastly.ToValue(input.Description))
}

func TestBuildUpdateInput(t *testing.T) {
	plan := Model{
		Name:           types.StringValue("renamed"),
		Description:    types.StringValue("new description"),
		Type:           types.StringValue(typeSlack),
		Authentication: mustMap(t, "webhook", "https://hooks.slack.com/x"),
	}

	input, diags := BuildUpdateInput(context.Background(), "int-id", plan)
	require.False(t, diags.HasError())

	assert.Equal(t, "int-id", input.ID)
	assert.Equal(t, "renamed", fastly.ToValue(input.Name))
	assert.Equal(t, "new description", fastly.ToValue(input.Description))
	assert.Equal(t, typeSlack, fastly.ToValue(input.Type))
	assert.Equal(t, map[string]string{"webhook": "https://hooks.slack.com/x"}, input.Config)
}

func TestFlattenToModel(t *testing.T) {
	prior := Model{
		Description:    types.StringValue("kept if API omits it"),
		Config:         mustMap(t, "baseurl", "https://old.example.com"),
		Authentication: mustMap(t, "token", "secret-not-echoed"),
	}

	i := &fastly.Integration{
		ID:   new("int-id"),
		Name: new("my integration"),
		Type: new(fastly.IntegrationTypeJiraIssue),
		Config: map[string]string{
			"baseurl": "https://new.example.com",
		},
	}

	m, diags := FlattenToModel(context.Background(), i, prior)
	require.False(t, diags.HasError())

	assert.Equal(t, "int-id", m.ID.ValueString())
	assert.Equal(t, "my integration", m.Name.ValueString())
	assert.Equal(t, fastly.IntegrationTypeJiraIssue, m.Type.ValueString())
	// Description isn't returned by the API here, so the prior value survives.
	assert.Equal(t, "kept if API omits it", m.Description.ValueString())

	var config map[string]string
	diags = m.Config.ElementsAs(context.Background(), &config, false)
	require.False(t, diags.HasError())
	assert.Equal(t, map[string]string{"baseurl": "https://new.example.com"}, config)

	// authentication is never returned by the API, so it's carried over unchanged.
	assert.True(t, m.Authentication.Equal(prior.Authentication))
}

func TestFlattenToModel_descriptionReturnedByAPIOverridesPrior(t *testing.T) {
	prior := Model{Description: types.StringValue("stale")}

	i := &fastly.Integration{
		ID:          new("int-id"),
		Name:        new("my integration"),
		Type:        new(fastly.IntegrationTypeOpsGenie),
		Description: new("fresh from API"),
	}

	m, diags := FlattenToModel(context.Background(), i, prior)
	require.False(t, diags.HasError())
	assert.Equal(t, "fresh from API", m.Description.ValueString())
}

func TestFlattenToModel_emptyDescriptionFromAPI(t *testing.T) {
	i := &fastly.Integration{
		ID:          new("int-id"),
		Name:        new("my integration"),
		Type:        new(fastly.IntegrationTypeOpsGenie),
		Description: new(""),
	}

	m, diags := FlattenToModel(context.Background(), i, Model{Description: types.StringNull()})
	require.False(t, diags.HasError())
	assert.True(t, m.Description.IsNull(), "an unset description must stay null")

	m, diags = FlattenToModel(context.Background(), i, Model{Description: types.StringValue("")})
	require.False(t, diags.HasError())
	assert.Equal(t, types.StringValue(""), m.Description, "an explicit empty description must stay empty")
}

func TestFlattenToModel_nilRemoteConfigKeepsPrior(t *testing.T) {
	prior := Model{Config: mustMap(t, "apikey", "still-here")}

	i := &fastly.Integration{
		ID:   new("int-id"),
		Name: new("my integration"),
		Type: new(fastly.IntegrationTypeJSM),
	}

	m, diags := FlattenToModel(context.Background(), i, prior)
	require.False(t, diags.HasError())
	assert.True(t, m.Config.Equal(prior.Config))
}

func TestWarnIfMailingListUnconfirmed(t *testing.T) {
	cases := []struct {
		name     string
		i        *fastly.Integration
		wantWarn bool
	}{
		{
			name:     "mailinglist unconfirmed warns",
			i:        &fastly.Integration{Type: new(typeMailingList), Status: new("pending")},
			wantWarn: true,
		},
		{
			name:     "mailinglist confirmed does not warn",
			i:        &fastly.Integration{Type: new(typeMailingList), Status: new("confirmed")},
			wantWarn: false,
		},
		{
			name:     "non-mailinglist type does not warn",
			i:        &fastly.Integration{Type: new(fastly.IntegrationTypeDatadog), Status: new("pending")},
			wantWarn: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var diags diag.Diagnostics
			warnIfMailingListUnconfirmed(&diags, c.i)
			assert.Equal(t, c.wantWarn, diags.WarningsCount() > 0)
		})
	}
}

func TestOmittedDescriptionKeepsEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		config, state, want types.String
	}{
		"configured value is planned as is":   {types.StringValue("x"), types.StringValue(""), types.StringValue("x")},
		"configured empty is planned as is":   {types.StringValue(""), types.StringNull(), types.StringValue("")},
		"omitted keeps a stored empty":        {types.StringNull(), types.StringValue(""), types.StringValue("")},
		"omitted clears a stored description": {types.StringNull(), types.StringValue("old"), types.StringNull()},
		"omitted on create stays null":        {types.StringNull(), types.StringNull(), types.StringNull()},
	} {
		t.Run(name, func(t *testing.T) {
			req := planmodifier.StringRequest{ConfigValue: tc.config, StateValue: tc.state, PlanValue: types.StringUnknown()}
			if !tc.config.IsNull() {
				req.PlanValue = tc.config
			}
			resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
			omittedDescriptionKeepsEmpty{}.PlanModifyString(context.Background(), req, resp)
			assert.Equal(t, tc.want, resp.PlanValue)
		})
	}
}
