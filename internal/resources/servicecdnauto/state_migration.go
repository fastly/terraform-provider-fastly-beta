package servicecdnauto

import (
	"context"
	"fmt"
	"math/big"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/gzip"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginghttps"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/settings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	legacyFastlyProviderAddress = "registry.terraform.io/fastly/fastly"
	legacyServiceVCLTypeName    = "fastly_service_vcl"
	legacyServiceVCLSchemaV1    = int64(1)
)

// MoveState declares the supported legacy SDKv2 -> Framework resource move.
//
// The migration CLI is expected to rewrite fastly_service_vcl configuration to
// fastly_service_cdn_auto and add a Terraform moved block. Terraform Core then
// invokes this mover to translate the persisted source state.
//
// The mover carries the state needed to make the first Read safe.
// The service ID preserves identity; force_destroy and reuse are
// Terraform lifecycle controls which are not returned by the Fastly API. Read
// repopulates service metadata, managed/active versions, and API-readable nested
// service configuration. Nested ACLs and dictionaries retain their own
// force_destroy flags and identities for verification on that first Read.
//
// HTTPS logging retains endpoint names and gzip-level hints, since refresh
// cannot distinguish all API defaults from explicitly configured zero values.
// Credentials and other endpoint attributes are still reconstructed by Read.
// Gzip likewise retains names and unset-list hints, since the API fills unset
// content_types and extensions with its own defaults.
//
// Legacy product_enablement state, including the configurable bot_management,
// ddos_protection and ngwaf products, is intentionally not copied to the target
// service state. Each product is instead split into a standalone
// fastly_service_product_* resource whose configuration carries its settings,
// and imported by service ID.
func (r *Resource) MoveState(_ context.Context) []resource.StateMover {
	sourceSchema := legacyServiceVCLMoveStateSchema()

	return []resource.StateMover{
		{
			SourceSchema: &sourceSchema,
			StateMover:   moveLegacyServiceVCLState,
		},
	}
}

var legacyServiceVCLSimpleProductNames = []string{
	"api_discovery",
	"brotli_compression",
	"domain_inspector",
	"image_optimizer",
	"log_explorer_insights",
	"origin_inspector",
	"websockets",
}

var legacyServiceVCLConfigurableProductNames = []string{
	"bot_management",
	"ddos_protection",
	"ngwaf",
}

// inspectLegacyProductEnablement reports whether persisted legacy
// product_enablement state can be safely omitted from the target service state.
//
// Every known product, configurable or not, can be split into a standalone
// fastly_service_product_* resource and imported by service ID.
func inspectLegacyProductEnablement(products types.Set) (supported bool, hasManagedProducts bool) {
	if products.IsNull() {
		return true, false
	}
	if products.IsUnknown() {
		return false, false
	}

	elements := products.Elements()
	if len(elements) == 0 {
		return true, false
	}
	if len(elements) != 1 {
		return false, false
	}

	product, ok := elements[0].(types.Object)
	if !ok || product.IsNull() || product.IsUnknown() {
		return false, false
	}

	return inspectLegacyProductAttributes(product.Attributes())
}

func inspectLegacyProductAttributes(attributes map[string]attr.Value) (supported bool, hasManagedProducts bool) {
	for name := range attributes {
		if name == "name" {
			continue
		}
		if !legacyServiceVCLProductNameIn(name, legacyServiceVCLSimpleProductNames) &&
			!legacyServiceVCLProductNameIn(name, legacyServiceVCLConfigurableProductNames) {
			return false, false
		}
	}

	for _, name := range legacyServiceVCLSimpleProductNames {
		value, ok := attributes[name].(types.Bool)
		if !ok || value.IsUnknown() {
			return false, false
		}
		if !value.IsNull() {
			hasManagedProducts = true
		}
	}

	for _, name := range legacyServiceVCLConfigurableProductNames {
		value, ok := attributes[name].(types.List)
		if !ok || value.IsUnknown() {
			return false, false
		}
		if value.IsNull() {
			continue
		}
		switch len(value.Elements()) {
		case 0:
		case 1:
			hasManagedProducts = true
		default:
			return false, false
		}
	}

	return true, hasManagedProducts
}

// inspectLegacyImageOptimizerDefaultSettings distinguishes an explicitly managed
// legacy settings block from the API's implicit Image Optimizer defaults.
// Refreshing implicit defaults into target state when no block was configured
// would make Terraform plan to remove/reset them during a service move.
func inspectLegacyImageOptimizerDefaultSettings(settings types.Set) (supported bool, managed bool) {
	if settings.IsNull() {
		return true, false
	}
	if settings.IsUnknown() {
		return false, false
	}
	elements := settings.Elements()
	if len(elements) == 0 {
		return true, false
	}
	if len(elements) != 1 {
		return false, false
	}
	setting, ok := elements[0].(types.Object)
	if !ok || setting.IsNull() || setting.IsUnknown() {
		return false, false
	}
	for _, value := range setting.Attributes() {
		if value.IsUnknown() {
			return false, false
		}
	}
	return true, true
}

func legacyServiceVCLProductNameIn(name string, names []string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

// legacyBackendIAMAbsent accepts the null/empty values written for backends
// without IAM. CDN Auto cannot represent configured IAM yet; a state move must
// not silently discard its settings. Do not put credential values in diagnostics.
func legacyBackendIAMAbsent(backends types.Set) bool {
	if backends.IsNull() {
		return true
	}
	if backends.IsUnknown() {
		return false
	}

	for _, value := range backends.Elements() {
		backend, ok := value.(types.Object)
		if !ok || backend.IsNull() || backend.IsUnknown() {
			return false
		}
		attrs := backend.Attributes()
		for _, name := range []string{"iam_vendor", "iam_product", "iam_region", "iam_role", "iam_external_id"} {
			field, ok := attrs[name].(types.String)
			if !ok || field.IsUnknown() || (!field.IsNull() && field.ValueString() != "") {
				return false
			}
		}
	}
	return true
}

func moveLegacyServiceVCLState(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if req.SourceProviderAddress != legacyFastlyProviderAddress || req.SourceTypeName != legacyServiceVCLTypeName {
		return
	}

	if req.SourceSchemaVersion != legacyServiceVCLSchemaV1 {
		resp.Diagnostics.AddError(
			"Unsupported legacy Fastly service state",
			fmt.Sprintf("fastly_service_cdn_auto can only move state from fastly_service_vcl schema version 1; received schema version %d. This state mover does not support that persisted state schema and requires a migration path that explicitly supports it.", req.SourceSchemaVersion),
		)
		return
	}

	if req.SourceState == nil {
		resp.Diagnostics.AddError(
			"Unable to decode legacy Fastly service state",
			"Terraform Plugin Framework did not provide decoded source state for fastly_service_vcl schema version 1. The legacy source schema declared by the state mover does not match the persisted SDKv2 state.",
		)
		return
	}

	resp.Diagnostics.Append(legacystate.CheckAutoLifecycle(ctx, req.SourceState, "fastly_service_cdn")...)
	if resp.Diagnostics.HasError() {
		return
	}

	var sourceID types.String
	var sourceForceDestroy types.Bool
	var sourceReuse types.Bool
	var sourceProductEnablement types.Set
	var sourceImageOptimizerDefaultSettings types.Set
	var sourceBackends types.Set
	var sourceHTTPS types.Set
	var sourceGzip types.Set
	var sourceDefaultHost types.String
	var sourceDefaultTTL, sourceStaleIfErrorTTL types.Number
	var sourceHTTP3, sourceStaleIfError types.Bool

	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("id"), &sourceID)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("force_destroy"), &sourceForceDestroy)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("reuse"), &sourceReuse)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("product_enablement"), &sourceProductEnablement)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("image_optimizer_default_settings"), &sourceImageOptimizerDefaultSettings)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("backend"), &sourceBackends)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("logging_https"), &sourceHTTPS)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("gzip"), &sourceGzip)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("default_host"), &sourceDefaultHost)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("default_ttl"), &sourceDefaultTTL)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("http3"), &sourceHTTP3)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("stale_if_error"), &sourceStaleIfError)...)
	resp.Diagnostics.Append(req.SourceState.GetAttribute(ctx, path.Root("stale_if_error_ttl"), &sourceStaleIfErrorTTL)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !legacyBackendIAMAbsent(sourceBackends) {
		resp.Diagnostics.AddError(
			"Unsupported legacy backend IAM authentication state",
			"fastly_service_cdn_auto cannot currently represent legacy backend IAM authentication. Keep this service on fastly_service_vcl until backend IAM migration is supported.",
		)
		return
	}

	supportedProductEnablement, hasManagedProducts := inspectLegacyProductEnablement(sourceProductEnablement)
	if !supportedProductEnablement {
		resp.Diagnostics.AddError(
			"Unsupported legacy product enablement state",
			"fastly_service_vcl product_enablement state can be migrated only when it contains known products in a well-formed shape. Unknown or malformed product state is blocked.",
		)
		return
	}

	supportedImageOptimizerSettings, hasManagedImageOptimizerSettings := inspectLegacyImageOptimizerDefaultSettings(sourceImageOptimizerDefaultSettings)
	if !supportedImageOptimizerSettings {
		resp.Diagnostics.AddError(
			"Unsupported legacy Image Optimizer default settings state",
			"fastly_service_vcl image_optimizer_default_settings state must contain at most one known settings object; malformed state cannot be migrated safely.",
		)
		return
	}

	if hasManagedProducts {
		resp.Diagnostics.AddWarning(
			"Legacy product enablement requires standalone resources",
			"The fastly_service_vcl product_enablement block is not copied into fastly_service_cdn_auto state. The migration configuration must represent managed products as standalone fastly_service_product_* resources and import their existing service-scoped state using the Fastly service ID.",
		)
	}

	if sourceID.IsNull() || sourceID.IsUnknown() || sourceID.ValueString() == "" {
		resp.Diagnostics.AddError(
			"Unable to migrate legacy Fastly service state",
			"The fastly_service_vcl state does not contain a Fastly service ID.",
		)
		return
	}

	https, httpsDiags := logginghttps.LegacyMoveState(sourceHTTPS)
	resp.Diagnostics.Append(httpsDiags...)
	gzips, gzipDiags := gzip.LegacyMoveState(sourceGzip)
	resp.Diagnostics.Append(gzipDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	moveLegacyCDNContainers(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	// SDKv2 optional booleans have false zero-value semantics. Normalize an
	// absent persisted value so it matches the defaults on the Framework resource
	// and does not introduce a migration-only plan diff.
	if sourceForceDestroy.IsNull() || sourceForceDestroy.IsUnknown() {
		sourceForceDestroy = types.BoolValue(false)
	}
	if sourceReuse.IsNull() || sourceReuse.IsUnknown() {
		sourceReuse = types.BoolValue(false)
	}

	resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("id"), sourceID)...)
	resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("force_destroy"), sourceForceDestroy)...)
	resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("reuse"), sourceReuse)...)
	migratedSettings, hasSettings, settingsErr := legacyServiceSettings(sourceDefaultHost, sourceDefaultTTL, sourceHTTP3, sourceStaleIfError, sourceStaleIfErrorTTL)
	if settingsErr != nil {
		resp.Diagnostics.AddError("Unsupported legacy service settings state", settingsErr.Error())
		return
	}
	if hasSettings {
		resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("settings"), []settings.NestedModel{migratedSettings})...)
	}
	// Keep only the prior endpoint names and gzip hints for the first Read.
	if len(https) != 0 {
		resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("logging_https"), https)...)
	}
	if len(gzips) != 0 {
		resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root("gzip"), gzips)...)
	}

	// Unlike a bare import, a moved resource has legacy state that tells us
	// whether Image Optimizer default settings were explicitly managed.
	// Force-refresh only in that case: Image Optimizer returns API defaults even
	// when no settings block was configured, and surfacing those defaults would
	// create a migration-only update that resets them.
	if hasManagedImageOptimizerSettings && resp.TargetPrivate != nil {
		resp.Diagnostics.Append(resp.TargetPrivate.SetKey(ctx, imageOptimizerImportedPrivateKey, []byte("true"))...)
	}
}

// legacyServiceSettings maps the top-level service settings of
// fastly_service_vcl to the target settings block. Read only queries settings
// when state already holds the block, and removing the block resets them, so
// the block is carried over only when a value differs from the API default.
// State cannot show whether a default was written in the configuration, so a
// service that sets and references a default value gets its settings block from
// one in-place update on the first plan instead.
func legacyServiceSettings(host types.String, ttl types.Number, http3, staleIfError types.Bool, staleTTL types.Number) (settings.NestedModel, bool, error) {
	migrated := settings.NestedModel{
		DefaultHost:     types.StringValue(settings.DefaultDefaultHost),
		DefaultTTL:      types.Int64Value(settings.DefaultDefaultTTL),
		HTTP3:           types.BoolValue(settings.DefaultHTTP3),
		StaleIfError:    types.BoolValue(settings.DefaultStaleIfError),
		StaleIfErrorTTL: types.Int64Value(settings.DefaultStaleIfErrorTTL),
	}
	defaults := migrated

	if !host.IsNull() && !host.IsUnknown() {
		migrated.DefaultHost = host
	}
	v, ok, err := nonNegativeInt64("default_ttl", ttl)
	if err != nil {
		return migrated, false, err
	}
	if ok {
		migrated.DefaultTTL = types.Int64Value(v)
	}
	if !http3.IsNull() && !http3.IsUnknown() {
		migrated.HTTP3 = http3
	}
	if !staleIfError.IsNull() && !staleIfError.IsUnknown() {
		migrated.StaleIfError = staleIfError
	}
	v, ok, err = nonNegativeInt64("stale_if_error_ttl", staleTTL)
	if err != nil {
		return migrated, false, err
	}
	if ok {
		migrated.StaleIfErrorTTL = types.Int64Value(v)
	}

	return migrated, !migrated.ModelsEqual(defaults), nil
}

// nonNegativeInt64 converts a known number exactly. A null or unknown number is
// absent; a known number that is fractional, negative or too large for int64
// has no representation in the target schema and is an error.
func nonNegativeInt64(name string, n types.Number) (int64, bool, error) {
	if n.IsNull() || n.IsUnknown() {
		return 0, false, nil
	}
	f := n.ValueBigFloat()
	v, accuracy := f.Int64()
	if !f.IsInt() || accuracy != big.Exact || v < 0 {
		return 0, false, fmt.Errorf("%s value %s is not a non-negative whole number that fits in a 64-bit integer", name, f.Text('g', -1))
	}
	return v, true, nil
}
