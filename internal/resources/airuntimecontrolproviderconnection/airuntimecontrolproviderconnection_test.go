package airuntimecontrolproviderconnection

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

func authObject(t *testing.T, auth AuthenticationModel) types.Object {
	t.Helper()
	obj, diags := types.ObjectValueFrom(context.Background(), authenticationAttrTypes, auth)
	require.False(t, diags.HasError(), diags)
	return obj
}

func nullAuth() AuthenticationModel {
	return AuthenticationModel{
		APIKey:              types.StringNull(),
		CustomerRoleARN:     types.StringNull(),
		PoolID:              types.StringNull(),
		WorkloadProviderID:  types.StringNull(),
		ServiceAccountEmail: types.StringNull(),
		ProjectID:           types.StringNull(),
		ProjectNumber:       types.StringNull(),
	}
}

func gcpAuth() AuthenticationModel {
	auth := nullAuth()
	auth.PoolID = types.StringValue("pool-1")
	auth.WorkloadProviderID = types.StringValue("provider-1")
	auth.ServiceAccountEmail = types.StringValue("ai-runtime-control@project.iam.gserviceaccount.com")
	auth.ProjectID = types.StringValue("project")
	auth.ProjectNumber = types.StringValue("123456")
	return auth
}

func TestSchemaAuthenticationIsSensitiveBlock(t *testing.T) {
	attrs := ResourceAttributes()

	auth, ok := attrs["authentication"].(schema.SingleNestedAttribute)
	require.True(t, ok)
	assert.True(t, auth.Required)

	apiKey, ok := auth.Attributes["api_key"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, apiKey.Sensitive)

	_, flat := attrs["api_key"]
	assert.False(t, flat, "api_key must not be a top-level attribute")
}

func TestValidateAuthFields(t *testing.T) {
	apiKeyAuth := nullAuth()
	apiKeyAuth.APIKey = types.StringValue("secret")

	awsAuth := nullAuth()
	awsAuth.CustomerRoleARN = types.StringValue("arn:aws:iam::123456789012:role/ai-runtime-control")

	unknownKey := nullAuth()
	unknownKey.APIKey = types.StringUnknown()

	tests := map[string]struct {
		authType string
		name     string
		baseURL  types.String
		region   types.String
		auth     AuthenticationModel
		errPaths []path.Path
	}{
		"api-key valid": {
			authType: AuthTypeAPIKey, name: "openai",
			baseURL: types.StringValue("https://api.openai.com"), region: types.StringNull(), auth: apiKeyAuth,
		},
		"api-key unknown key is deferred": {
			authType: AuthTypeAPIKey, name: "openai",
			baseURL: types.StringValue("https://api.openai.com"), region: types.StringNull(), auth: unknownKey,
		},
		"api-key missing fields": {
			authType: AuthTypeAPIKey, name: "openai",
			baseURL: types.StringNull(), region: types.StringValue("us-east-1"), auth: nullAuth(),
			errPaths: []path.Path{path.Root("base_url"), path.Root("region"), path.Root("authentication").AtName("api_key")},
		},
		"aws-iam valid": {
			authType: AuthTypeAWSIAM, name: NameBedrock,
			baseURL: types.StringNull(), region: types.StringValue("us-east-1"), auth: awsAuth,
		},
		"aws-iam rejects api-key fields and wrong name": {
			authType: AuthTypeAWSIAM, name: "anthropic",
			baseURL: types.StringValue("https://api.anthropic.com"), region: types.StringValue("us-east-1"), auth: func() AuthenticationModel {
				a := awsAuth
				a.APIKey = types.StringValue("secret")
				return a
			}(),
			errPaths: []path.Path{path.Root("base_url"), path.Root("authentication").AtName("api_key"), path.Root("name")},
		},
		"gcp-iam valid": {
			authType: AuthTypeGCPIAM, name: NameVertex,
			baseURL: types.StringNull(), region: types.StringValue("us-central1"), auth: gcpAuth(),
		},
		"gcp-iam missing project number": {
			authType: AuthTypeGCPIAM, name: NameVertex,
			baseURL: types.StringNull(), region: types.StringValue("us-central1"), auth: func() AuthenticationModel {
				a := gcpAuth()
				a.ProjectNumber = types.StringNull()
				return a
			}(),
			errPaths: []path.Path{path.Root("authentication").AtName("project_number")},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			diags := validateAuthFields(tt.authType, types.StringValue(tt.name), tt.baseURL, tt.region, tt.auth)
			require.Len(t, diags.Errors(), len(tt.errPaths), diags)
			for i, d := range diags.Errors() {
				withPath, ok := d.(interface{ Path() path.Path })
				require.True(t, ok)
				assert.True(t, withPath.Path().Equal(tt.errPaths[i]), "error %d path = %s, want %s", i, withPath.Path(), tt.errPaths[i])
			}
		})
	}
}

func TestBaseURLValidators(t *testing.T) {
	attrs := ResourceAttributes()
	baseURL := attrs["base_url"].(schema.StringAttribute)

	tests := map[string]bool{
		"https://api.openai.com":          true,
		"http://localhost:8080/proxy":     true,
		"https://api.openai.com/":         false,
		"https://api.openai.com/v1":       false,
		"api.openai.com":                  false,
		"ftp://api.openai.com":            false,
		"https://api.openai.com/v1/proxy": true,
	}
	for value, valid := range tests {
		t.Run(value, func(t *testing.T) {
			req := validator.StringRequest{Path: path.Root("base_url"), ConfigValue: types.StringValue(value)}
			resp := &validator.StringResponse{}
			for _, v := range baseURL.Validators {
				v.ValidateString(context.Background(), req, resp)
			}
			assert.Equal(t, valid, !resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}
}

func TestBuildCreateInput(t *testing.T) {
	ctx := context.Background()
	auth := nullAuth()
	auth.APIKey = types.StringValue("secret")
	models, _ := types.SetValueFrom(ctx, types.StringType, []string{"gpt-4o-mini", "gpt-4o"})

	input, diags := BuildCreateInput(ctx, Model{
		Name:           types.StringValue("openai"),
		AuthType:       types.StringValue(AuthTypeAPIKey),
		Models:         models,
		BaseURL:        types.StringValue("https://api.openai.com"),
		Region:         types.StringNull(),
		Authentication: authObject(t, auth),
	})
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, "openai", *input.Name)
	assert.Equal(t, AuthTypeAPIKey, *input.AuthType)
	assert.Equal(t, []string{"gpt-4o", "gpt-4o-mini"}, input.Models)
	assert.Equal(t, "https://api.openai.com", *input.BaseURL)
	assert.Equal(t, "secret", *input.APIKey)
	assert.Nil(t, input.Region)
	assert.Nil(t, input.CustomerRoleARN)
	assert.Nil(t, input.PoolID)
}

func TestBuildUpdateInputOnlySendsChanges(t *testing.T) {
	ctx := context.Background()
	models, _ := types.SetValueFrom(ctx, types.StringType, []string{"gemini-2.0-flash"})
	moreModels, _ := types.SetValueFrom(ctx, types.StringType, []string{"gemini-2.0-flash", "gemini-2.5-pro"})

	state := Model{
		Models:         models,
		BaseURL:        types.StringNull(),
		Region:         types.StringValue("us-central1"),
		Authentication: authObject(t, gcpAuth()),
	}

	newAuth := gcpAuth()
	newAuth.ProjectNumber = types.StringValue("654321")
	plan := state
	plan.Models = moreModels
	plan.Authentication = authObject(t, newAuth)

	input, diags := BuildUpdateInput(ctx, "pc-id", plan, state)
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, "pc-id", *input.ID)
	assert.Equal(t, []string{"gemini-2.0-flash", "gemini-2.5-pro"}, input.Models)
	assert.Equal(t, "654321", *input.ProjectNumber)
	assert.Nil(t, input.Region)
	assert.Nil(t, input.PoolID)
	assert.Nil(t, input.ProjectID)
	assert.Nil(t, input.APIKey)
}

func TestBuildUpdateInputSendsAllCredentialsAfterImport(t *testing.T) {
	ctx := context.Background()
	models, _ := types.SetValueFrom(ctx, types.StringType, []string{"gemini-2.0-flash"})

	state := Model{
		Models:         models,
		Region:         types.StringValue("us-central1"),
		Authentication: types.ObjectNull(authenticationAttrTypes),
	}
	plan := state
	plan.Authentication = authObject(t, gcpAuth())

	input, diags := BuildUpdateInput(ctx, "pc-id", plan, state)
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, "pool-1", *input.PoolID)
	assert.Equal(t, "provider-1", *input.WorkloadProviderID)
	assert.Equal(t, "ai-runtime-control@project.iam.gserviceaccount.com", *input.ServiceAccountEmail)
	assert.Equal(t, "project", *input.ProjectID)
	assert.Equal(t, "123456", *input.ProjectNumber)
	assert.Nil(t, input.Models)
}

func TestFlattenToModel(t *testing.T) {
	ctx := context.Background()
	auth := authObject(t, gcpAuth())

	model, diags := FlattenToModel(ctx, &providerconnection.ProviderConnection{
		ID:        "pc-id",
		Name:      "vertex",
		AuthType:  AuthTypeGCPIAM,
		Models:    []string{"gemini-2.0-flash"},
		Region:    "us-central1",
		SecretID:  "secret-id",
		CreatedAt: "2026-12-01T00:00:00Z",
		UpdatedAt: "2026-12-02T00:00:00Z",
	}, auth)
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, types.StringValue("pc-id"), model.ID)
	assert.Equal(t, types.StringValue(AuthTypeGCPIAM), model.AuthType)
	assert.True(t, model.BaseURL.IsNull())
	assert.Equal(t, types.StringValue("us-central1"), model.Region)
	assert.True(t, model.Authentication.Equal(auth), "authentication must be carried forward")
	assert.Equal(t, types.StringValue("secret-id"), model.SecretID)
}

func TestFlattenToModelDefaultsAuthType(t *testing.T) {
	model, diags := FlattenToModel(context.Background(), &providerconnection.ProviderConnection{
		ID:      "pc-id",
		BaseURL: "https://api.openai.com",
	}, types.ObjectUnknown(authenticationAttrTypes))
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, types.StringValue(AuthTypeAPIKey), model.AuthType)
	assert.True(t, model.Region.IsNull())
	assert.True(t, model.Authentication.IsNull())
}

func TestUpgradeLegacyModel(t *testing.T) {
	models, _ := types.SetValueFrom(context.Background(), types.StringType, []string{"gpt-4o"})

	model := upgradeLegacyModel(legacyModel{
		ID:        types.StringValue("pc-id"),
		Name:      types.StringValue("openai"),
		APIKey:    types.StringValue("secret"),
		BaseURL:   types.StringValue("https://api.openai.com"),
		Models:    models,
		SecretID:  types.StringValue("secret-id"),
		CreatedAt: types.StringValue("2026-12-01T00:00:00Z"),
		UpdatedAt: types.StringValue("2026-12-02T00:00:00Z"),
	})

	assert.Equal(t, types.StringValue(AuthTypeAPIKey), model.AuthType)
	assert.True(t, model.Region.IsNull())
	assert.Equal(t, map[string]attr.Value{
		"api_key":               types.StringValue("secret"),
		"customer_role_arn":     types.StringNull(),
		"pool_id":               types.StringNull(),
		"workload_provider_id":  types.StringNull(),
		"service_account_email": types.StringNull(),
		"project_id":            types.StringNull(),
		"project_number":        types.StringNull(),
	}, model.Authentication.Attributes())
}
