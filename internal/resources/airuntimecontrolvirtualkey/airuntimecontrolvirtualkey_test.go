package airuntimecontrolvirtualkey

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

func TestSchemaHasNoModel(t *testing.T) {
	attrs := ResourceAttributes()

	_, hasModel := attrs["model"]
	assert.False(t, hasModel)
	_, flatToken := attrs["access_token"]
	assert.False(t, flatToken, "access_token must not be a top-level attribute")

	auth, ok := attrs["authentication"].(schema.SingleNestedAttribute)
	require.True(t, ok)
	assert.True(t, auth.Computed)
	token, ok := auth.Attributes["access_token"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, token.Sensitive)
}

func TestExpiresAtRemovalRequiresReplace(t *testing.T) {
	expiresAt := ResourceAttributes()["expires_at"].(schema.StringAttribute)
	require.Len(t, expiresAt.PlanModifiers, 1)

	tests := map[string]struct {
		state, plan types.String
		want        bool
	}{
		"removed": {types.StringValue("2026-08-05T17:13:36Z"), types.StringNull(), true},
		"changed": {types.StringValue("2026-08-05T17:13:36Z"), types.StringValue("2026-09-05T17:13:36Z"), false},
		"added":   {types.StringNull(), types.StringValue("2026-08-05T17:13:36Z"), false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			req := planmodifier.StringRequest{
				Path:       path.Root("expires_at"),
				StateValue: tt.state,
				PlanValue:  tt.plan,
				State:      tfsdk.State{Raw: nonNullObject()},
				Plan:       tfsdk.Plan{Raw: nonNullObject()},
			}
			resp := &planmodifier.StringResponse{PlanValue: tt.plan}
			expiresAt.PlanModifiers[0].PlanModifyString(context.Background(), req, resp)
			assert.Equal(t, tt.want, resp.RequiresReplace)
		})
	}
}

func nonNullObject() tftypes.Value {
	return tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})
}

func TestRFC3339Validator(t *testing.T) {
	for value, valid := range map[string]bool{
		"2026-08-05T17:13:36Z":      true,
		"2026-08-05T13:13:36-04:00": true,
		"2026-08-05":                false,
		"not-a-timestamp":           false,
	} {
		t.Run(value, func(t *testing.T) {
			resp := &validator.StringResponse{}
			rfc3339Validator{}.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("expires_at"), ConfigValue: types.StringValue(value),
			}, resp)
			assert.Equal(t, valid, !resp.Diagnostics.HasError())
		})
	}
}

func TestPreferEquivalentTimestamp(t *testing.T) {
	remote := "2026-08-05T17:13:36Z"

	assert.Equal(t, types.StringValue("2026-08-05T13:13:36-04:00"),
		preferEquivalentTimestamp(&remote, types.StringValue("2026-08-05T13:13:36-04:00")))
	assert.Equal(t, types.StringValue(remote),
		preferEquivalentTimestamp(&remote, types.StringValue("2026-08-06T17:13:36Z")))
	assert.Equal(t, types.StringValue(remote), preferEquivalentTimestamp(&remote, types.StringNull()))
	assert.True(t, preferEquivalentTimestamp(nil, types.StringValue(remote)).IsNull())
}

func TestBuildCreateInputOmitsUnset(t *testing.T) {
	input, err := BuildCreateInput(Model{
		Name:              types.StringValue("key"),
		ProviderName:      types.StringValue("Anthropic"),
		ExpiresAt:         types.StringNull(),
		SecurityEnabled:   types.BoolUnknown(),
		SecurityAction:    types.StringUnknown(),
		RPMLimit:          types.Int64Value(60),
		TPMLimit:          types.Int64Null(),
		SpendLimitEnabled: types.BoolValue(true),
	})
	require.NoError(t, err)

	body, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"key","provider":"Anthropic","rpm_limit":60}`, string(body))
}

func TestBuildCreateInputSendsExpiresAtInUTC(t *testing.T) {
	input, err := BuildCreateInput(Model{
		Name:         types.StringValue("key"),
		ProviderName: types.StringValue("Anthropic"),
		ExpiresAt:    types.StringValue("2026-08-05T13:13:36-04:00"),
	})
	require.NoError(t, err)

	body, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"key","provider":"Anthropic","expires_at":"2026-08-05T17:13:36Z"}`, string(body))
}

func TestBuildUpdateInput(t *testing.T) {
	state := Model{
		Name:              types.StringValue("key"),
		ProviderName:      types.StringValue("Anthropic"),
		ExpiresAt:         types.StringValue("2026-08-05T17:13:36Z"),
		SecurityEnabled:   types.BoolValue(true),
		SecurityAction:    types.StringValue("log"),
		RPMLimit:          types.Int64Value(60),
		TPMLimit:          types.Int64Value(1000),
		SpendLimitEnabled: types.BoolValue(false),
	}

	plan := state
	plan.ExpiresAt = types.StringValue("2026-08-05T13:13:36-04:00")
	plan.SecurityAction = types.StringValue("block")
	plan.RPMLimit = types.Int64Null()
	plan.SpendLimitEnabled = types.BoolValue(true)

	input, err := BuildUpdateInput("key-id", plan, state)
	require.NoError(t, err)

	body, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"security_action":"block","rpm_limit":null,"spend_limit_enabled":true}`, string(body))
}

func TestFlattenToModel(t *testing.T) {
	prior := Model{
		ExpiresAt:      types.StringValue("2026-08-05T13:13:36-04:00"),
		Authentication: NewAuthenticationObject("token"),
	}

	model := FlattenToModel(&key.VirtualKeyListItem{
		ID:                "key-id",
		Name:              "key",
		Provider:          "Anthropic",
		Type:              "virtual_key",
		ExpiresAt:         new("2026-08-05T17:13:36Z"),
		SecurityEnabled:   new(true),
		SecurityAction:    new("block"),
		TPMLimit:          new(1000),
		SpendLimitEnabled: true,
	}, prior)

	assert.Equal(t, types.StringValue("key-id"), model.ID)
	assert.Equal(t, types.StringValue("Anthropic"), model.ProviderName)
	assert.Equal(t, prior.ExpiresAt, model.ExpiresAt)
	assert.Equal(t, types.BoolValue(true), model.SecurityEnabled)
	assert.Equal(t, types.StringValue("block"), model.SecurityAction)
	assert.True(t, model.RPMLimit.IsNull())
	assert.Equal(t, types.Int64Value(1000), model.TPMLimit)
	assert.True(t, model.LastUsedAt.IsNull())
	assert.True(t, model.Authentication.Equal(prior.Authentication))
}

func TestUpgradeLegacyModel(t *testing.T) {
	model := upgradeLegacyModel(legacyModel{
		ID:                  types.StringValue("key-id"),
		AccessToken:         types.StringValue("token"),
		Model:               types.StringValue("claude-sonnet-4-20250514"),
		Name:                types.StringValue("key"),
		ProviderName:        types.StringValue("Anthropic"),
		ExpiresAt:           types.StringValue(""),
		LastUsedAt:          types.StringValue(""),
		RPMLimit:            types.Int64Value(0),
		TPMLimit:            types.Int64Value(500),
		SecurityAction:      types.StringValue(""),
		SecurityEnabled:     types.BoolValue(false),
		SpendLimitEnabled:   types.BoolNull(),
		SpendLimitEnabledOn: types.StringValue(""),
	})

	assert.True(t, model.Authentication.Equal(NewAuthenticationObject("token")))
	assert.True(t, model.ExpiresAt.IsNull())
	assert.True(t, model.LastUsedAt.IsNull())
	assert.True(t, model.RPMLimit.IsNull())
	assert.Equal(t, types.Int64Value(500), model.TPMLimit)
	assert.True(t, model.SecurityAction.IsNull())
	assert.Equal(t, types.BoolValue(false), model.SpendLimitEnabled)
	assert.True(t, model.SpendLimitEnabledOn.IsNull())
}

func TestPartialCreateStateHasNoUnknowns(t *testing.T) {
	plan := Model{
		ExpiresAt:      types.StringNull(),
		Authentication: NewAuthenticationObject("token"),
	}
	state := partialCreateState(&key.VirtualKeyWithToken{
		VirtualKey:  key.VirtualKey{ID: "key-id", Name: "key", Provider: "Anthropic"},
		AccessToken: "token",
	}, plan)

	assert.Equal(t, types.StringValue("key-id"), state.ID)
	assert.True(t, state.Authentication.Equal(plan.Authentication))
	for name, v := range map[string]interface{ IsUnknown() bool }{
		"security_enabled": state.SecurityEnabled,
		"security_action":  state.SecurityAction,
		"spend_limit_on":   state.SpendLimitEnabledOn,
		"last_used_at":     state.LastUsedAt,
		"updated_at":       state.UpdatedAt,
	} {
		assert.False(t, v.IsUnknown(), name)
	}
}
