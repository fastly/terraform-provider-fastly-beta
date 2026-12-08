package backend

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	fastly "github.com/fastly/go-fastly/v19/fastly"
)

func iamNestedModel() NestedModel {
	m := fullNestedModel()
	m.IAMVendor = types.StringValue("aws")
	m.IAMProduct = types.StringValue("s3")
	m.IAMRegion = types.StringValue("us-east-1")
	m.Authentication = NewAuthenticationObject(
		types.StringValue("arn:aws:iam::123456789012:role/test-role"),
		types.StringValue("customer-id"),
	)
	return m
}

func TestFlattenIAM(t *testing.T) {
	tests := []struct {
		name           string
		api            fastly.Backend
		wantVendor     types.String
		wantProduct    types.String
		wantRegion     types.String
		wantAuthNull   bool
		wantRole       types.String
		wantExternalID types.String
	}{
		{
			name: "all fields set",
			api: fastly.Backend{
				IAMVendor: new("aws"), IAMProduct: new("s3"), IAMRegion: new("us-east-1"),
				IAMRole: new("arn:aws:iam::123456789012:role/test-role"), IAMExternalID: new("customer-id"),
			},
			wantVendor:     types.StringValue("aws"),
			wantProduct:    types.StringValue("s3"),
			wantRegion:     types.StringValue("us-east-1"),
			wantRole:       types.StringValue("arn:aws:iam::123456789012:role/test-role"),
			wantExternalID: types.StringValue("customer-id"),
		},
		{
			name: "unset external ID is null inside authentication",
			api: fastly.Backend{
				IAMVendor: new("aws"), IAMRole: new("arn:aws:iam::123456789012:role/test-role"),
			},
			wantVendor:     types.StringValue("aws"),
			wantProduct:    types.StringNull(),
			wantRegion:     types.StringNull(),
			wantRole:       types.StringValue("arn:aws:iam::123456789012:role/test-role"),
			wantExternalID: types.StringNull(),
		},
		{
			name:         "nil fields are null",
			api:          fastly.Backend{},
			wantVendor:   types.StringNull(),
			wantProduct:  types.StringNull(),
			wantRegion:   types.StringNull(),
			wantAuthNull: true,
		},
		{
			name: "empty strings are null",
			api: fastly.Backend{
				IAMVendor: new(""), IAMProduct: new(""), IAMRegion: new(""), IAMRole: new(""), IAMExternalID: new(""),
			},
			wantVendor:   types.StringNull(),
			wantProduct:  types.StringNull(),
			wantRegion:   types.StringNull(),
			wantAuthNull: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := tt.api
			api.Name = new("origin")
			m := FlattenToNestedModel(&api)

			assert.Equal(t, tt.wantVendor, m.IAMVendor)
			assert.Equal(t, tt.wantProduct, m.IAMProduct)
			assert.Equal(t, tt.wantRegion, m.IAMRegion)
			if tt.wantAuthNull {
				assert.True(t, m.Authentication.IsNull())
				assert.Equal(t, types.ObjectNull(authenticationAttributeTypes), m.Authentication)
				return
			}
			assert.Equal(t, NewAuthenticationObject(tt.wantRole, tt.wantExternalID), m.Authentication)
		})
	}
}

func TestBuildCreateInputIAM(t *testing.T) {
	t.Run("set fields are sent", func(t *testing.T) {
		input := BuildCreateInput("svc", 1, iamNestedModel())
		assert.Equal(t, new("aws"), input.IAMVendor)
		assert.Equal(t, new("s3"), input.IAMProduct)
		assert.Equal(t, new("us-east-1"), input.IAMRegion)
		assert.Equal(t, new("arn:aws:iam::123456789012:role/test-role"), input.IAMRole)
		assert.Equal(t, new("customer-id"), input.IAMExternalID)
	})

	t.Run("unset fields are omitted", func(t *testing.T) {
		input := BuildCreateInput("svc", 1, fullNestedModel())
		assert.Nil(t, input.IAMVendor)
		assert.Nil(t, input.IAMProduct)
		assert.Nil(t, input.IAMRegion)
		assert.Nil(t, input.IAMRole)
		assert.Nil(t, input.IAMExternalID)
	})
}

func TestBuildUpdateInputIAM(t *testing.T) {
	t.Run("set fields are sent", func(t *testing.T) {
		input := BuildUpdateInput("svc", 1, iamNestedModel())
		assert.Equal(t, new("aws"), input.IAMVendor)
		assert.Equal(t, new("s3"), input.IAMProduct)
		assert.Equal(t, new("us-east-1"), input.IAMRegion)
		assert.Equal(t, new("arn:aws:iam::123456789012:role/test-role"), input.IAMRole)
		assert.Equal(t, new("customer-id"), input.IAMExternalID)
	})

	t.Run("removed fields are cleared with empty strings", func(t *testing.T) {
		input := BuildUpdateInput("svc", 1, fullNestedModel())
		assert.Equal(t, new(""), input.IAMVendor)
		assert.Equal(t, new(""), input.IAMProduct)
		assert.Equal(t, new(""), input.IAMRegion)
		assert.Equal(t, new(""), input.IAMRole)
		assert.Equal(t, new(""), input.IAMExternalID)
	})
}

func TestModelsEqualIAM(t *testing.T) {
	base := iamNestedModel()
	assert.True(t, base.ModelsEqual(iamNestedModel()))

	mutations := map[string]func(*NestedModel){
		"vendor":  func(m *NestedModel) { m.IAMVendor = types.StringNull() },
		"product": func(m *NestedModel) { m.IAMProduct = types.StringValue("execute-api") },
		"region":  func(m *NestedModel) { m.IAMRegion = types.StringValue("eu-west-1") },
		"role": func(m *NestedModel) {
			m.Authentication = NewAuthenticationObject(types.StringValue("other"), types.StringValue("customer-id"))
		},
		"external_id": func(m *NestedModel) { m.Authentication = NewAuthenticationObject(m.IAMRole(), types.StringNull()) },
		"auth_null":   func(m *NestedModel) { m.Authentication = types.ObjectNull(authenticationAttributeTypes) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			other := iamNestedModel()
			mutate(&other)
			assert.False(t, base.ModelsEqual(other))
		})
	}
}

func TestIAMRoundTripIsEqual(t *testing.T) {
	desired := iamNestedModel()
	input := BuildCreateInput("svc", 1, desired)
	remote := &fastly.Backend{
		Name: input.Name, Address: input.Address,
		IAMVendor: input.IAMVendor, IAMProduct: input.IAMProduct, IAMRegion: input.IAMRegion,
		IAMRole: input.IAMRole, IAMExternalID: input.IAMExternalID,
	}
	flattened := FlattenToNestedModel(remote)
	assert.Equal(t, desired.IAMVendor, flattened.IAMVendor)
	assert.Equal(t, desired.IAMProduct, flattened.IAMProduct)
	assert.Equal(t, desired.IAMRegion, flattened.IAMRegion)
	assert.Equal(t, desired.Authentication, flattened.Authentication)
}

func TestIAMAttributesInAllBackendSchemas(t *testing.T) {
	for name, attrs := range map[string]map[string]schema.Attribute{
		"resource": ResourceAttributes(),
		"cdn":      NestedBlockSchema().NestedObject.Attributes,
		"compute":  ComputeNestedBlockSchema().NestedObject.Attributes,
	} {
		for _, attr := range []string{"iam_vendor", "iam_product", "iam_region", "authentication"} {
			assert.Contains(t, attrs, attr, "%s schema missing %s", name, attr)
		}
	}
}

func TestComputeNestedModelKeepsIAM(t *testing.T) {
	m := iamNestedModel()
	got := m.ToCompute().ToNested()
	assert.Equal(t, m.IAMVendor, got.IAMVendor)
	assert.Equal(t, m.IAMProduct, got.IAMProduct)
	assert.Equal(t, m.IAMRegion, got.IAMRegion)
	assert.Equal(t, m.Authentication, got.Authentication)
}
