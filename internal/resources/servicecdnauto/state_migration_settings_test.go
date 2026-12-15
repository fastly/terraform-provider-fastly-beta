package servicecdnauto

import (
	"context"
	"math/big"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/settings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The legacy top-level service settings become the settings block on the
// target. The mover must carry them over so references to them keep their value
// immediately after the move, and so the first plan shows no settings diff.
func TestMoveLegacyServiceVCLStateCarriesServiceSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	source := newLegacyMoveSourceState(t, mover)
	var raw map[string]tftypes.Value
	if err := source.Raw.As(&raw); err != nil {
		t.Fatalf("decoding legacy state: %v", err)
	}
	raw["default_host"] = tftypes.NewValue(tftypes.String, "origin.example.com")
	raw["default_ttl"] = tftypes.NewValue(tftypes.Number, big.NewFloat(2147483648))
	raw["http3"] = tftypes.NewValue(tftypes.Bool, true)
	raw["stale_if_error"] = tftypes.NewValue(tftypes.Bool, true)
	raw["stale_if_error_ttl"] = tftypes.NewValue(tftypes.Number, big.NewFloat(43200))
	source.Raw = tftypes.NewValue(source.Raw.Type(), raw)

	resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}
	mover.StateMover(ctx, resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           source,
		SourceTypeName:        legacyServiceVCLTypeName,
	}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("state mover returned diagnostics: %v", resp.Diagnostics)
	}

	var got []settings.NestedModel
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("settings"), &got); diags.HasError() {
		t.Fatalf("GetAttribute(settings) returned diagnostics: %v", diags)
	}
	if len(got) != 1 {
		t.Fatalf("settings blocks = %d, want 1 carrying the legacy top-level settings", len(got))
	}
	want := settings.NestedModel{
		DefaultHost:     types.StringValue("origin.example.com"),
		DefaultTTL:      types.Int64Value(2147483648),
		HTTP3:           types.BoolValue(true),
		StaleIfError:    types.BoolValue(true),
		StaleIfErrorTTL: types.Int64Value(43200),
	}
	if !got[0].DefaultHost.Equal(want.DefaultHost) ||
		!got[0].DefaultTTL.Equal(want.DefaultTTL) ||
		!got[0].HTTP3.Equal(want.HTTP3) ||
		!got[0].StaleIfError.Equal(want.StaleIfError) ||
		!got[0].StaleIfErrorTTL.Equal(want.StaleIfErrorTTL) {
		t.Errorf("settings = %#v, want %#v", got[0], want)
	}
}

// A service that never configured these settings has no settings block after
// migration, so the mover must not create one: an unconfigured block would be
// planned for removal and reset the settings.
func TestMoveLegacyServiceVCLStateOmitsDefaultServiceSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	source := newLegacyMoveSourceState(t, mover)
	var raw map[string]tftypes.Value
	if err := source.Raw.As(&raw); err != nil {
		t.Fatalf("decoding legacy state: %v", err)
	}
	raw["default_host"] = tftypes.NewValue(tftypes.String, "")
	raw["default_ttl"] = tftypes.NewValue(tftypes.Number, big.NewFloat(3600))
	raw["http3"] = tftypes.NewValue(tftypes.Bool, false)
	raw["stale_if_error"] = tftypes.NewValue(tftypes.Bool, false)
	raw["stale_if_error_ttl"] = tftypes.NewValue(tftypes.Number, big.NewFloat(43200))
	source.Raw = tftypes.NewValue(source.Raw.Type(), raw)

	resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}
	mover.StateMover(ctx, resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           source,
		SourceTypeName:        legacyServiceVCLTypeName,
	}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("state mover returned diagnostics: %v", resp.Diagnostics)
	}

	var got []settings.NestedModel
	if diags := resp.TargetState.GetAttribute(ctx, path.Root("settings"), &got); diags.HasError() {
		t.Fatalf("GetAttribute(settings) returned diagnostics: %v", diags)
	}
	if len(got) != 0 {
		t.Fatalf("settings = %#v, want none for a service with only default settings", got)
	}
}

// A known TTL the target cannot represent must stop the move instead of
// silently falling back to the default.
func TestMoveLegacyServiceVCLStateRejectsUnrepresentableServiceSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceVCLSchemaV1Mover(ctx, t, r)

	source := newLegacyMoveSourceState(t, mover)
	var raw map[string]tftypes.Value
	if err := source.Raw.As(&raw); err != nil {
		t.Fatalf("decoding legacy state: %v", err)
	}
	raw["default_ttl"] = tftypes.NewValue(tftypes.Number, big.NewFloat(-1))
	source.Raw = tftypes.NewValue(source.Raw.Type(), raw)

	resp := resource.MoveStateResponse{TargetState: newCDNAutoTargetState(ctx, t, r)}
	mover.StateMover(ctx, resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceVCLSchemaV1,
		SourceState:           source,
		SourceTypeName:        legacyServiceVCLTypeName,
	}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("state mover accepted a negative default_ttl")
	}
}
