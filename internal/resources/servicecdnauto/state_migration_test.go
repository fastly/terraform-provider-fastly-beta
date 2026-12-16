package servicecdnauto

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMoveStateDeclaresLegacyServiceVCLMover(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)

	_ = legacyServiceVCLSchemaV1Mover(ctx, t, r)
}

func TestMoveStateSourceSchemaMatchesLegacyServiceVCLSchemaV1(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	fixture := readLegacyServiceVCLTypeFixture(t)
	if fixture.Version != legacyServiceVCLSchemaV1 {
		t.Fatalf("fixture schema version = %d, want %d", fixture.Version, legacyServiceVCLSchemaV1)
	}

	got := mover.SourceSchema.Type().TerraformType(ctx)
	want := fixtureBlockTerraformType(t, fixture.Block)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy move-state Terraform type does not match SDKv2 schema-v1 fixture\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestInspectLegacyImageOptimizerDefaultSettings(t *testing.T) {
	t.Parallel()

	attrs := map[string]attr.Type{"name": types.StringType}
	objectType := types.ObjectType{AttrTypes: attrs}
	setting := func(name string) attr.Value {
		return types.ObjectValueMust(attrs, map[string]attr.Value{"name": types.StringValue(name)})
	}

	tests := []struct {
		name      string
		settings  types.Set
		supported bool
		managed   bool
	}{
		{"absent", types.SetNull(objectType), true, false},
		{"empty", types.SetValueMust(objectType, nil), true, false},
		{"configured", types.SetValueMust(objectType, []attr.Value{setting("image_optimizer_default_settings")}), true, true},
		{"unknown set", types.SetUnknown(objectType), false, false},
		{"multiple blocks", types.SetValueMust(objectType, []attr.Value{setting("one"), setting("two")}), false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			supported, managed := inspectLegacyImageOptimizerDefaultSettings(tc.settings)
			if supported != tc.supported || managed != tc.managed {
				t.Errorf("inspectLegacyImageOptimizerDefaultSettings() = (%t, %t), want (%t, %t)",
					supported, managed, tc.supported, tc.managed)
			}
		})
	}
}

func TestMoveLegacyServiceVCLState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	sourceState := newLegacyMoveSourceState(t, mover)
	targetState := newCDNAutoTargetState(ctx, t, r)

	req := resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           sourceState,
		SourceTypeName:        legacyServiceVCLTypeName,
	}
	resp := resource.MoveStateResponse{
		TargetState: targetState,
	}

	mover.StateMover(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("state mover returned diagnostics: %v", resp.Diagnostics)
	}
	if got := len(resp.Diagnostics); got != 0 {
		t.Fatalf("state mover returned %d diagnostics for service without product_enablement, want 0: %v", got, resp.Diagnostics)
	}

	var gotID types.String
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
		t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
	}
	if gotID.ValueString() != "SID123" {
		t.Errorf("id = %q, want SID123", gotID.ValueString())
	}

	var gotForceDestroy types.Bool
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("force_destroy"), &gotForceDestroy); diags.HasError() {
		t.Fatalf("GetAttribute(force_destroy) returned diagnostics: %v", diags)
	}
	if !gotForceDestroy.ValueBool() {
		t.Error("force_destroy = false, want true")
	}

	var gotReuse types.Bool
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("reuse"), &gotReuse); diags.HasError() {
		t.Fatalf("GetAttribute(reuse) returned diagnostics: %v", diags)
	}
	if gotReuse.ValueBool() {
		t.Error("reuse = true, want false")
	}
}

func TestMoveLegacyServiceVCLStateRejectsUnsupportedSchemaVersion(t *testing.T) {
	t.Parallel()

	for _, version := range []int64{0, 2} {
		t.Run(fmt.Sprintf("schema version %d", version), func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			r := NewResource().(*Resource)
			mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

			req := resource.MoveStateRequest{
				SourceProviderAddress: legacyFastlyProviderAddress,
				SourceSchemaVersion:   version,
				SourceState:           newLegacyMoveSourceState(t, mover),
				SourceTypeName:        legacyServiceVCLTypeName,
			}
			resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}

			mover.StateMover(ctx, req, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatalf("state mover accepted schema version %d, want an error", version)
			}
		})
	}
}

func TestMoveLegacyServiceVCLStateRejectsNilSourceState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	req := resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceTypeName:        legacyServiceVCLTypeName,
	}
	resp := resource.MoveStateResponse{
		TargetState: newCDNAutoTargetState(ctx, t, r),
	}

	mover.StateMover(ctx, req, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("state mover accepted nil source state, want an error")
	}
}

func TestMoveLegacyServiceVCLStateAllowsSimpleProductEnablement(t *testing.T) {
	t.Parallel()

	for _, productName := range legacyServiceVCLSimpleProductNames {
		t.Run(productName, func(t *testing.T) {
			testMoveLegacyServiceVCLStateWithSimpleProducts(
				t,
				map[string]bool{productName: true},
				1,
			)
		})
	}

	tests := []struct {
		name            string
		products        map[string]bool
		wantDiagnostics int
	}{
		{
			name: "multiple simple products",
			products: map[string]bool{
				"domain_inspector": true,
				"origin_inspector": true,
				"websockets":       true,
			},
			wantDiagnostics: 1,
		},
		{
			name:            "explicitly disabled simple product",
			products:        map[string]bool{"domain_inspector": false},
			wantDiagnostics: 1,
		},
		{
			name:            "product block with no simple product values",
			products:        map[string]bool{},
			wantDiagnostics: 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testMoveLegacyServiceVCLStateWithSimpleProducts(t, test.products, test.wantDiagnostics)
		})
	}
}

func testMoveLegacyServiceVCLStateWithSimpleProducts(
	t *testing.T,
	products map[string]bool,
	wantDiagnostics int,
) {
	t.Helper()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	req := resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           newLegacyMoveSourceStateWithSimpleProducts(t, mover, products),
		SourceTypeName:        legacyServiceVCLTypeName,
	}
	resp := resource.MoveStateResponse{
		TargetState: newCDNAutoTargetState(ctx, t, r),
	}

	mover.StateMover(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("state mover rejected supported simple product_enablement: %v", resp.Diagnostics)
	}
	if got := len(resp.Diagnostics); got != wantDiagnostics {
		t.Fatalf("state mover returned %d diagnostics, want %d: %v", got, wantDiagnostics, resp.Diagnostics)
	}

	var gotID types.String
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
		t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
	}
	if gotID.ValueString() != "SID123" {
		t.Errorf("id = %q, want SID123", gotID.ValueString())
	}
}

func TestMoveLegacyServiceVCLStateAllowsConfigurableProductEnablement(t *testing.T) {
	t.Parallel()

	for _, productName := range legacyServiceVCLConfigurableProductNames {
		t.Run(productName, func(t *testing.T) {
			ctx := context.Background()
			r := NewResource().(*Resource)
			mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

			req := resource.MoveStateRequest{
				SourceProviderAddress: legacyFastlyProviderAddress,
				SourceSchemaVersion:   legacyServiceVCLSchemaV1,
				SourceState:           newLegacyMoveSourceStateWithConfiguredProduct(t, mover, productName),
				SourceTypeName:        legacyServiceVCLTypeName,
			}
			resp := resource.MoveStateResponse{
				TargetState: newCDNAutoTargetState(ctx, t, r),
			}

			mover.StateMover(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("state mover rejected legacy configurable product %q: %v", productName, resp.Diagnostics)
			}
			if got := len(resp.Diagnostics); got != 1 {
				t.Fatalf("state mover returned %d diagnostics, want 1 standalone-resource warning: %v", got, resp.Diagnostics)
			}

			var gotID types.String
			if diags := resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
				t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
			}
			if gotID.ValueString() != "SID123" {
				t.Errorf("id = %q, want SID123", gotID.ValueString())
			}
		})
	}
}

func TestMoveLegacyServiceVCLStateRejectsMultipleProductEnablementElements(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	req := resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState: newLegacyMoveSourceStateWithProductEnablement(
			t,
			mover,
			func(productType tftypes.Object, values map[string]tftypes.Value) {
				setLegacySimpleProductValue(t, productType, values, "domain_inspector", true)
			},
			func(productType tftypes.Object, values map[string]tftypes.Value) {
				setLegacySimpleProductValue(t, productType, values, "origin_inspector", true)
			},
		),
		SourceTypeName: legacyServiceVCLTypeName,
	}
	resp := resource.MoveStateResponse{
		TargetState: newCDNAutoTargetState(ctx, t, r),
	}

	mover.StateMover(ctx, req, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("state mover accepted multiple legacy product_enablement elements, want an error")
	}
}

func TestInspectLegacyProductAttributesRejectsUnknownProduct(t *testing.T) {
	t.Parallel()

	attributes := make(map[string]attr.Value, len(legacyServiceVCLSimpleProductNames)+len(legacyServiceVCLConfigurableProductNames)+2)
	attributes["name"] = types.StringValue("products")

	for _, name := range legacyServiceVCLSimpleProductNames {
		attributes[name] = types.BoolNull()
	}
	for _, name := range legacyServiceVCLConfigurableProductNames {
		attributes[name] = types.ListNull(types.StringType)
	}

	attributes["future_product"] = types.BoolValue(true)

	supported, _ := inspectLegacyProductAttributes(attributes)
	if supported {
		t.Fatal("legacy product enablement inspection accepted an unknown product attribute, want rejection")
	}
}

func TestMoveLegacyServiceVCLStateIgnoresUnrelatedSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		providerAddress string
		typeName        string
	}{
		{
			name:            "provider",
			providerAddress: "registry.terraform.io/example/other",
			typeName:        legacyServiceVCLTypeName,
		},
		{
			name:            "resource type",
			providerAddress: legacyFastlyProviderAddress,
			typeName:        "fastly_service_compute",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			r := NewResource().(*Resource)
			mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

			req := resource.MoveStateRequest{
				SourceProviderAddress: test.providerAddress,
				SourceSchemaVersion:   legacyServiceVCLSchemaV1,
				SourceState:           newLegacyMoveSourceState(t, mover),
				SourceTypeName:        test.typeName,
			}
			resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}

			mover.StateMover(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("state mover returned diagnostics for unrelated source: %v", resp.Diagnostics)
			}

			var gotID types.String
			if diags := resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
				t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
			}
			if !gotID.IsNull() {
				t.Errorf("id = %v, want null for unrelated source", gotID)
			}
		})
	}
}

func legacyServiceVCLSchemaV1Mover(ctx context.Context, t *testing.T, r *Resource) resource.StateMover {
	t.Helper()

	fixture := readLegacyServiceVCLTypeFixture(t)
	if fixture.Version != legacyServiceVCLSchemaV1 {
		t.Fatalf("fixture schema version = %d, want %d", fixture.Version, legacyServiceVCLSchemaV1)
	}
	want := fixtureBlockTerraformType(t, fixture.Block)

	var matches []resource.StateMover
	for _, mover := range r.MoveState(ctx) {
		if mover.SourceSchema == nil {
			continue
		}
		if reflect.DeepEqual(mover.SourceSchema.Type().TerraformType(ctx), want) {
			matches = append(matches, mover)
		}
	}

	if len(matches) != 1 {
		t.Fatalf("MoveState() returned %d movers matching legacy fastly_service_vcl schema version 1, want 1", len(matches))
	}

	return matches[0]
}

type legacyServiceVCLTypeFixture struct {
	Version int64                  `json:"version"`
	Block   legacyBlockTypeFixture `json:"block"`
}

type legacyBlockTypeFixture struct {
	Attributes map[string]json.RawMessage          `json:"attributes"`
	BlockTypes map[string]legacyNestedBlockFixture `json:"block_types"`
}

type legacyNestedBlockFixture struct {
	NestingMode string                 `json:"nesting_mode"`
	Block       legacyBlockTypeFixture `json:"block"`
}

func readLegacyServiceVCLTypeFixture(t *testing.T) legacyServiceVCLTypeFixture {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", "legacy_service_vcl_schema_v1_10_5_0_type.json"))
	if err != nil {
		t.Fatalf("read legacy schema fixture: %v", err)
	}

	var fixture legacyServiceVCLTypeFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode legacy schema fixture: %v", err)
	}

	return fixture
}

func fixtureBlockTerraformType(t *testing.T, block legacyBlockTypeFixture) tftypes.Type {
	t.Helper()

	attributeTypes := make(map[string]tftypes.Type, len(block.Attributes)+len(block.BlockTypes))

	for name, rawType := range block.Attributes {
		attributeTypes[name] = fixtureAttributeTerraformType(t, rawType)
	}

	for name, nested := range block.BlockTypes {
		elementType := fixtureBlockTerraformType(t, nested.Block)

		switch nested.NestingMode {
		case "set":
			attributeTypes[name] = tftypes.Set{ElementType: elementType}
		case "list":
			attributeTypes[name] = tftypes.List{ElementType: elementType}
		case "map":
			attributeTypes[name] = tftypes.Map{ElementType: elementType}
		default:
			t.Fatalf("unsupported legacy nested block mode %q for %q", nested.NestingMode, name)
		}
	}

	return tftypes.Object{AttributeTypes: attributeTypes}
}

func fixtureAttributeTerraformType(t *testing.T, raw json.RawMessage) tftypes.Type {
	t.Helper()

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode Terraform type %s: %v", raw, err)
	}

	return fixtureTerraformType(t, value)
}

func fixtureTerraformType(t *testing.T, value any) tftypes.Type {
	t.Helper()

	switch value := value.(type) {
	case string:
		switch value {
		case "string":
			return tftypes.String
		case "bool":
			return tftypes.Bool
		case "number":
			return tftypes.Number
		default:
			t.Fatalf("unsupported legacy scalar type %q", value)
		}

	case []any:
		if len(value) != 2 {
			t.Fatalf("invalid legacy collection type %#v", value)
		}

		kind, ok := value[0].(string)
		if !ok {
			t.Fatalf("invalid legacy collection kind %#v", value[0])
		}
		elementType := fixtureTerraformType(t, value[1])

		switch kind {
		case "set":
			return tftypes.Set{ElementType: elementType}
		case "list":
			return tftypes.List{ElementType: elementType}
		case "map":
			return tftypes.Map{ElementType: elementType}
		default:
			t.Fatalf("unsupported legacy collection type %q", kind)
		}

	default:
		t.Fatalf("unsupported legacy Terraform type fixture value %#v", value)
	}

	return nil
}

func newLegacyMoveSourceState(t *testing.T, mover resource.StateMover) *tfsdk.State {
	t.Helper()

	sourceSchema := *mover.SourceSchema
	fixture := readLegacyServiceVCLTypeFixture(t)
	terraformType := fixtureBlockTerraformType(t, fixture.Block)
	objectType, ok := terraformType.(tftypes.Object)
	if !ok {
		t.Fatalf("legacy SDKv2 fixture type = %T, want tftypes.Object", terraformType)
	}

	values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for name, attrType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, "SID123")
	values["force_destroy"] = tftypes.NewValue(tftypes.Bool, true)
	values["reuse"] = tftypes.NewValue(tftypes.Bool, false)

	return &tfsdk.State{
		Raw:    tftypes.NewValue(objectType, values),
		Schema: sourceSchema,
	}
}

func newLegacyMoveSourceStateWithSimpleProducts(
	t *testing.T,
	mover resource.StateMover,
	products map[string]bool,
) *tfsdk.State {
	t.Helper()

	return newLegacyMoveSourceStateWithProductEnablement(t, mover, func(productType tftypes.Object, values map[string]tftypes.Value) {
		for name, enabled := range products {
			setLegacySimpleProductValue(t, productType, values, name, enabled)
		}
	})
}

func setLegacySimpleProductValue(
	t *testing.T,
	productType tftypes.Object,
	values map[string]tftypes.Value,
	name string,
	enabled bool,
) {
	t.Helper()

	attrType, ok := productType.AttributeTypes[name]
	if !ok {
		t.Fatalf("legacy product_enablement has no %q attribute", name)
	}
	if !reflect.DeepEqual(attrType, tftypes.Bool) {
		t.Fatalf("legacy product_enablement.%s type = %T, want tftypes.Bool", name, attrType)
	}
	values[name] = tftypes.NewValue(attrType, enabled)
}

func newLegacyMoveSourceStateWithConfiguredProduct(
	t *testing.T,
	mover resource.StateMover,
	productName string,
) *tfsdk.State {
	t.Helper()

	return newLegacyMoveSourceStateWithProductEnablement(t, mover, func(productType tftypes.Object, values map[string]tftypes.Value) {
		listType, ok := productType.AttributeTypes[productName].(tftypes.List)
		if !ok {
			t.Fatalf("legacy product_enablement.%s type = %T, want tftypes.List", productName, productType.AttributeTypes[productName])
		}
		elementType, ok := listType.ElementType.(tftypes.Object)
		if !ok {
			t.Fatalf("legacy product_enablement.%s element type = %T, want tftypes.Object", productName, listType.ElementType)
		}

		elementValues := make(map[string]tftypes.Value, len(elementType.AttributeTypes))
		for name, attrType := range elementType.AttributeTypes {
			elementValues[name] = tftypes.NewValue(attrType, nil)
		}
		if enabledType, ok := elementType.AttributeTypes["enabled"]; ok {
			elementValues["enabled"] = tftypes.NewValue(enabledType, true)
		}

		values[productName] = tftypes.NewValue(
			listType,
			[]tftypes.Value{tftypes.NewValue(elementType, elementValues)},
		)
	})
}

func newLegacyMoveSourceStateWithProductEnablement(
	t *testing.T,
	mover resource.StateMover,
	configures ...func(productType tftypes.Object, values map[string]tftypes.Value),
) *tfsdk.State {
	t.Helper()

	sourceSchema := *mover.SourceSchema
	fixture := readLegacyServiceVCLTypeFixture(t)
	terraformType := fixtureBlockTerraformType(t, fixture.Block)
	rootType, ok := terraformType.(tftypes.Object)
	if !ok {
		t.Fatalf("legacy SDKv2 fixture type = %T, want tftypes.Object", terraformType)
	}

	productSetType, ok := rootType.AttributeTypes["product_enablement"].(tftypes.Set)
	if !ok {
		t.Fatalf("product_enablement type = %T, want tftypes.Set", rootType.AttributeTypes["product_enablement"])
	}
	productObjectType, ok := productSetType.ElementType.(tftypes.Object)
	if !ok {
		t.Fatalf("product_enablement element type = %T, want tftypes.Object", productSetType.ElementType)
	}

	productElements := make([]tftypes.Value, 0, len(configures))
	for _, configure := range configures {
		productValues := make(map[string]tftypes.Value, len(productObjectType.AttributeTypes))
		for name, attrType := range productObjectType.AttributeTypes {
			if _, ok := attrType.(tftypes.List); ok {
				productValues[name] = tftypes.NewValue(attrType, []tftypes.Value{})
				continue
			}
			productValues[name] = tftypes.NewValue(attrType, nil)
		}
		productValues["name"] = tftypes.NewValue(tftypes.String, "products")
		configure(productObjectType, productValues)
		productElements = append(productElements, tftypes.NewValue(productObjectType, productValues))
	}

	rootValues := make(map[string]tftypes.Value, len(rootType.AttributeTypes))
	for name, attrType := range rootType.AttributeTypes {
		rootValues[name] = tftypes.NewValue(attrType, nil)
	}
	rootValues["id"] = tftypes.NewValue(tftypes.String, "SID123")
	rootValues["force_destroy"] = tftypes.NewValue(tftypes.Bool, true)
	rootValues["reuse"] = tftypes.NewValue(tftypes.Bool, false)
	rootValues["product_enablement"] = tftypes.NewValue(productSetType, productElements)

	return &tfsdk.State{
		Raw:    tftypes.NewValue(rootType, rootValues),
		Schema: sourceSchema,
	}
}

func newCDNAutoTargetState(ctx context.Context, t *testing.T, r *Resource) tfsdk.State {
	t.Helper()

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("Schema() returned diagnostics: %v", schemaResp.Diagnostics)
	}

	return tfsdk.State{
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		Schema: schemaResp.Schema,
	}
}

func newLegacyMoveSourceStateWithImageOptimizerSettings(
	t *testing.T,
	mover resource.StateMover,
	settings ...map[string]tftypes.Value,
) *tfsdk.State {
	t.Helper()

	state := newLegacyMoveSourceState(t, mover)
	rootType, ok := state.Raw.Type().(tftypes.Object)
	if !ok {
		t.Fatalf("legacy state type = %T, want tftypes.Object", state.Raw.Type())
	}
	setType, ok := rootType.AttributeTypes["image_optimizer_default_settings"].(tftypes.Set)
	if !ok {
		t.Fatalf("image_optimizer_default_settings type = %T, want tftypes.Set", rootType.AttributeTypes["image_optimizer_default_settings"])
	}
	elementType, ok := setType.ElementType.(tftypes.Object)
	if !ok {
		t.Fatalf("image_optimizer_default_settings element type = %T, want tftypes.Object", setType.ElementType)
	}

	elements := make([]tftypes.Value, 0, len(settings))
	for i, overrides := range settings {
		values := make(map[string]tftypes.Value, len(elementType.AttributeTypes))
		for name, attrType := range elementType.AttributeTypes {
			values[name] = tftypes.NewValue(attrType, nil)
		}
		values["name"] = tftypes.NewValue(tftypes.String, fmt.Sprintf("image_optimizer_default_settings_%d", i))
		maps.Copy(values, overrides)
		elements = append(elements, tftypes.NewValue(elementType, values))
	}

	var raw map[string]tftypes.Value
	if err := state.Raw.As(&raw); err != nil {
		t.Fatalf("decoding legacy state: %v", err)
	}
	raw["image_optimizer_default_settings"] = tftypes.NewValue(setType, elements)
	state.Raw = tftypes.NewValue(rootType, raw)
	return state
}

func defaultImageOptimizerSettings() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"allow_video":   tftypes.NewValue(tftypes.Bool, false),
		"jpeg_quality":  tftypes.NewValue(tftypes.Number, 85),
		"jpeg_type":     tftypes.NewValue(tftypes.String, "auto"),
		"resize_filter": tftypes.NewValue(tftypes.String, "lanczos3"),
		"upscale":       tftypes.NewValue(tftypes.Bool, false),
		"webp":          tftypes.NewValue(tftypes.Bool, false),
		"webp_quality":  tftypes.NewValue(tftypes.Number, 85),
	}
}

func nonDefaultImageOptimizerSettings() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"allow_video":   tftypes.NewValue(tftypes.Bool, true),
		"jpeg_quality":  tftypes.NewValue(tftypes.Number, 60),
		"jpeg_type":     tftypes.NewValue(tftypes.String, "progressive"),
		"resize_filter": tftypes.NewValue(tftypes.String, "nearest"),
		"upscale":       tftypes.NewValue(tftypes.Bool, true),
		"webp":          tftypes.NewValue(tftypes.Bool, true),
		"webp_quality":  tftypes.NewValue(tftypes.Number, 70),
	}
}

func TestMoveLegacyServiceVCLStateImageOptimizerDefaultSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		settings []map[string]tftypes.Value
		wantErr  bool
	}{
		{name: "explicit non-default settings", settings: []map[string]tftypes.Value{nonDefaultImageOptimizerSettings()}},
		{name: "explicit default settings", settings: []map[string]tftypes.Value{defaultImageOptimizerSettings()}},
		{name: "no settings block"},
		{
			name:     "multiple settings blocks",
			settings: []map[string]tftypes.Value{nonDefaultImageOptimizerSettings(), nonDefaultImageOptimizerSettings()},
			wantErr:  true,
		},
		{
			name: "unknown attribute value",
			settings: []map[string]tftypes.Value{{
				"jpeg_quality": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
			}},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			r := NewResource().(*Resource)
			mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

			req := resource.MoveStateRequest{
				SourceProviderAddress: legacyFastlyProviderAddress,
				SourceSchemaVersion:   legacyServiceVCLSchemaV1,
				SourceState:           newLegacyMoveSourceStateWithImageOptimizerSettings(t, mover, tc.settings...),
				SourceTypeName:        legacyServiceVCLTypeName,
			}
			resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}

			mover.StateMover(ctx, req, &resp)

			if tc.wantErr {
				if !resp.Diagnostics.HasError() {
					t.Fatal("state mover accepted unsupported Image Optimizer settings, want an error")
				}
				var gotID types.String
				resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID)
				if !gotID.IsNull() {
					t.Errorf("rejected move wrote id %q to target state, want none", gotID.ValueString())
				}
				return
			}

			if got := len(resp.Diagnostics); got != 0 {
				t.Fatalf("state mover returned %d diagnostics, want 0: %v", got, resp.Diagnostics)
			}
			var gotID types.String
			if diags := resp.TargetState.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
				t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
			}
			if gotID.ValueString() != "SID123" {
				t.Errorf("id = %q, want SID123", gotID.ValueString())
			}

			// The sparse target state never carries the block. For managed settings
			// the private-state marker (asserted at the provider level) makes the
			// first Read fetch it from the API; without a block, none is fetched.
			var gotSettings types.List
			if diags := resp.TargetState.GetAttribute(ctx, path.Root("image_optimizer_default_settings"), &gotSettings); diags.HasError() {
				t.Fatalf("GetAttribute(image_optimizer_default_settings) returned diagnostics: %v", diags)
			}
			if len(gotSettings.Elements()) != 0 {
				t.Errorf("target state carries %d image_optimizer_default_settings elements, want 0", len(gotSettings.Elements()))
			}
		})
	}
}

func TestInspectLegacyImageOptimizerDefaultSettingsNonDefaultValues(t *testing.T) {
	t.Parallel()

	attrs := map[string]attr.Type{
		"name":         types.StringType,
		"jpeg_quality": types.NumberType,
		"webp":         types.BoolType,
	}
	objectType := types.ObjectType{AttrTypes: attrs}
	object := func(quality attr.Value) attr.Value {
		return types.ObjectValueMust(attrs, map[string]attr.Value{
			"name":         types.StringValue("image_optimizer_default_settings"),
			"jpeg_quality": quality,
			"webp":         types.BoolValue(true),
		})
	}

	supported, managed := inspectLegacyImageOptimizerDefaultSettings(
		types.SetValueMust(objectType, []attr.Value{object(types.NumberValue(big.NewFloat(60)))}),
	)
	if !supported || !managed {
		t.Errorf("non-default settings = (%t, %t), want (true, true)", supported, managed)
	}

	supported, managed = inspectLegacyImageOptimizerDefaultSettings(
		types.SetValueMust(objectType, []attr.Value{object(types.NumberUnknown())}),
	)
	if supported || managed {
		t.Errorf("unknown attribute = (%t, %t), want (false, false)", supported, managed)
	}
}

// Backends, including IAM settings, are rebuilt by Read rather than copied.
func TestMoveLegacyServiceVCLStateAllowsBackendIAM(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	sourceState := newLegacyMoveSourceState(t, mover)
	objectType := sourceState.Raw.Type().(tftypes.Object)
	setType, ok := objectType.AttributeTypes["backend"].(tftypes.Set)
	if !ok {
		t.Fatalf("legacy backend type = %T, want tftypes.Set", objectType.AttributeTypes["backend"])
	}
	elementType := setType.ElementType.(tftypes.Object)
	backendValues := make(map[string]tftypes.Value, len(elementType.AttributeTypes))
	for name, attrType := range elementType.AttributeTypes {
		backendValues[name] = tftypes.NewValue(attrType, nil)
	}
	for name, value := range map[string]string{
		"name": "origin", "address": "example.s3.us-east-1.amazonaws.com",
		"iam_vendor": "aws", "iam_product": "s3", "iam_region": "us-east-1",
		"iam_role": "arn:aws:iam::123456789012:role/test-role", "iam_external_id": "SYNTHETIC_EXTERNAL_ID",
	} {
		backendValues[name] = tftypes.NewValue(tftypes.String, value)
	}
	var values map[string]tftypes.Value
	if err := sourceState.Raw.As(&values); err != nil {
		t.Fatal(err)
	}
	values["backend"] = tftypes.NewValue(setType, []tftypes.Value{tftypes.NewValue(elementType, backendValues)})
	sourceState.Raw = tftypes.NewValue(objectType, values)

	resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}
	mover.StateMover(ctx, resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           sourceState,
		SourceTypeName:        legacyServiceVCLTypeName,
	}, &resp)
	if len(resp.Diagnostics) != 0 {
		t.Fatalf("state mover returned diagnostics for an IAM backend: %v", resp.Diagnostics)
	}

	var gotBackends types.List
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("backend"), &gotBackends); diags.HasError() {
		t.Fatalf("GetAttribute(backend) returned diagnostics: %v", diags)
	}
	if len(gotBackends.Elements()) != 0 {
		t.Fatalf("backend copied into target state (%d elements); Read must rebuild it", len(gotBackends.Elements()))
	}
}
