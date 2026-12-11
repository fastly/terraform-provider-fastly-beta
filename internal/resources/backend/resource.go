package backend

import (
	"context"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
	"github.com/fastly/terraform-provider-fastly-beta/internal/importutil"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resourceidentity"
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"
	"github.com/fastly/terraform-provider-fastly-beta/internal/validation"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/fastly/go-fastly/v19/fastly"
)

var (
	_ resource.Resource                = &Resource{}
	_ resource.ResourceWithImportState = &Resource{}
	_ resource.ResourceWithIdentity    = &Resource{}
)

type Resource struct {
	providerData *fastlyclient.Data
}

func NewResource() resource.Resource {
	return &Resource{}
}

type Model struct {
	NestedModel
	ID      types.String `tfsdk:"id"`
	Service types.String `tfsdk:"service_id"`
	Version types.Int64  `tfsdk:"version"`
}

func (r *Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_backend"
}

func (r *Resource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = resourceidentity.NamedVersionedSchema()
}

func (r *Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fastly service backend resource. Writes directly to the specified writable service version.",
		Attributes:  ResourceAttributes(),
	}
}

func (r *Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	data, diags := fastlyclient.FromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || data == nil {
		return
	}

	r.providerData = data
}

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := validation.EnsureServiceTypeSupported(ctx, r.providerData.TypeChecker, plan.Service.ValueString(), "fastly_service_backend", service.TypeVCL, service.TypeCompute); err != nil {
		resp.Diagnostics.AddError("Unsupported Fastly service type", err.Error())
		return
	}

	tflog.Debug(ctx, "Creating Fastly service backend", map[string]any{
		"service_id": plan.Service.ValueString(),
		"version":    plan.Version.ValueInt64(),
		"name":       service.StringValue(plan.Name),
	})

	isCompute, err := r.rejectPQKEXOnCompute(ctx, plan.Service.ValueString(), plan.NestedModel, &resp.Diagnostics)
	if err != nil || resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.providerData.VersionChecker.EnsureMutable(ctx, plan.Service.ValueString(), int(plan.Version.ValueInt64()))...)
	if resp.Diagnostics.HasError() {
		return
	}

	opts := BuildCreateInput(plan.Service.ValueString(), int(plan.Version.ValueInt64()), plan.NestedModel)

	b, err := r.providerData.Client.CreateBackend(ctx, opts)
	if err != nil {
		resp.Diagnostics.AddError("Error creating explicit service backend", err.Error())
		return
	}

	flatten(ctx, b, &plan)
	clearPQKEXOnCompute(isCompute, &plan.NestedModel)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if !resp.Diagnostics.HasError() && resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.Set(ctx, resourceidentity.NamedVersioned(plan.Service, plan.Name))...)
	}
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading Fastly service backend from API", map[string]any{
		"service_id": state.Service.ValueString(),
		"version":    state.Version.ValueInt64(),
		"name":       state.Name.ValueString(),
	})

	b, err := r.providerData.Client.GetBackend(ctx, &fastly.GetBackendInput{
		ServiceID:      state.Service.ValueString(),
		ServiceVersion: int(state.Version.ValueInt64()),
		Name:           state.Name.ValueString(),
	})
	if err != nil {
		if errors.IsNotFound(err) {
			tflog.Warn(ctx, "Service backend not found, removing from state", map[string]any{
				"service_id": state.Service.ValueString(),
				"name":       state.Name.ValueString(),
			})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading explicit service backend", err.Error())
		return
	}

	flatten(ctx, b, &state)
	serviceType, err := r.providerData.TypeChecker.GetType(ctx, state.Service.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error determining Fastly service type", err.Error())
		return
	}
	clearPQKEXOnCompute(serviceType == service.TypeCompute, &state.NestedModel)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if !resp.Diagnostics.HasError() && resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.Set(ctx, resourceidentity.NamedVersioned(state.Service, state.Name))...)
	}
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Model
	var state Model

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := validation.EnsureServiceTypeSupported(ctx, r.providerData.TypeChecker, plan.Service.ValueString(), "fastly_service_backend", service.TypeVCL, service.TypeCompute); err != nil {
		resp.Diagnostics.AddError("Unsupported Fastly service type", err.Error())
		return
	}

	isCompute, err := r.rejectPQKEXOnCompute(ctx, plan.Service.ValueString(), plan.NestedModel, &resp.Diagnostics)
	if err != nil || resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.providerData.VersionChecker.EnsureMutable(ctx, plan.Service.ValueString(), int(plan.Version.ValueInt64()))...)
	if resp.Diagnostics.HasError() {
		return
	}

	opts := BuildUpdateInput(
		plan.Service.ValueString(),
		int(plan.Version.ValueInt64()),
		plan.NestedModel,
	)
	if isCompute {
		opts.SSLEnablePQKEX = nil
	}

	tflog.Debug(ctx, "Updating Fastly service backend", map[string]any{
		"service_id": opts.ServiceID,
		"version":    opts.ServiceVersion,
		"name":       opts.Name,
	})

	b, err := r.providerData.Client.UpdateBackend(ctx, opts)
	if err != nil {
		resp.Diagnostics.AddError("Error updating explicit service backend", err.Error())
		return
	}

	flatten(ctx, b, &plan)
	clearPQKEXOnCompute(isCompute, &plan.NestedModel)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if !resp.Diagnostics.HasError() && resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.Set(ctx, resourceidentity.NamedVersioned(plan.Service, plan.Name))...)
	}
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting Fastly service backend", map[string]any{
		"service_id": state.Service.ValueString(),
		"version":    state.Version.ValueInt64(),
		"name":       state.Name.ValueString(),
	})

	if err := validation.EnsureServiceTypeSupported(ctx, r.providerData.TypeChecker, state.Service.ValueString(), "fastly_service_backend", service.TypeVCL, service.TypeCompute); err != nil {
		if errors.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Unsupported Fastly service type", err.Error())
		return
	}

	notFound, diags := r.providerData.VersionChecker.EnsureMutableForDelete(ctx, state.Service.ValueString(), int(state.Version.ValueInt64()))
	resp.Diagnostics.Append(diags...)
	if notFound || resp.Diagnostics.HasError() {
		return
	}

	err := r.providerData.Client.DeleteBackend(ctx, &fastly.DeleteBackendInput{
		ServiceID:      state.Service.ValueString(),
		ServiceVersion: int(state.Version.ValueInt64()),
		Name:           state.Name.ValueString(),
	})
	if err != nil {
		if errors.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting explicit service backend", err.Error())
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resourceidentity.ImportNamedVersioned(ctx, r.providerData.Client, req, resp)
		return
	}

	serviceID, version, name, err := importutil.ParseCompositeID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			"Expected import ID in format: service_id/version/name\n"+
				"For example: service123/3/origin\n\n"+
				"Error: "+err.Error(),
		)
		return
	}

	tflog.Debug(ctx, "Importing backend", map[string]any{
		"service_id": serviceID,
		"version":    version,
		"name":       name,
	})

	b, err := r.providerData.Client.GetBackend(ctx, &fastly.GetBackendInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
		Name:           name,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error importing backend", err.Error())
		return
	}

	var state Model
	state.Service = types.StringValue(serviceID)
	state.Version = types.Int64Value(int64(version))
	flatten(ctx, b, &state)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if !resp.Diagnostics.HasError() && resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.Set(ctx, resourceidentity.NamedVersioned(state.Service, state.Name))...)
	}
}

// rejectPQKEXOnCompute reports whether serviceID is a Compute service and adds an error if
// ssl_enable_pq_kex is configured on one: the setting is CDN-only.
func (r *Resource) rejectPQKEXOnCompute(ctx context.Context, serviceID string, m NestedModel, diags *diag.Diagnostics) (bool, error) {
	serviceType, err := r.providerData.TypeChecker.GetType(ctx, serviceID)
	if err != nil {
		diags.AddError("Error determining Fastly service type", err.Error())
		return false, err
	}
	isCompute := serviceType == service.TypeCompute
	if isCompute && PQKEXMode(m.SSLEnablePQKEX) != DefaultSSLEnablePQKEX {
		diags.AddAttributeError(
			path.Root("ssl_enable_pq_kex"),
			"Unsupported attribute for Compute services",
			"ssl_enable_pq_kex is only available on CDN services. Remove it from this fastly_service_backend, or attach it to a CDN service.",
		)
	}
	return isCompute, nil
}

// clearPQKEXOnCompute resets ssl_enable_pq_kex to "default" for Compute services, where the API reports
// post-quantum key exchange as on by default regardless of configuration.
func clearPQKEXOnCompute(isCompute bool, m *NestedModel) {
	if isCompute {
		m.SSLEnablePQKEX = types.StringValue(DefaultSSLEnablePQKEX)
	}
}
