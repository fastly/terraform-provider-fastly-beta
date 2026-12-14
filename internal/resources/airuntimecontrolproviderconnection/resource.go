package airuntimecontrolproviderconnection

import (
	"context"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resourceidentity"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

const typeNameSuffix = "_ai_runtime_control_provider_connection"

var (
	_ resource.Resource                   = &Resource{}
	_ resource.ResourceWithConfigure      = &Resource{}
	_ resource.ResourceWithImportState    = &Resource{}
	_ resource.ResourceWithIdentity       = &Resource{}
	_ resource.ResourceWithValidateConfig = &Resource{}
)

type Resource struct {
	client *fastly.Client
}

func NewResource() resource.Resource {
	return &Resource{}
}

func (r *Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + typeNameSuffix
}

func (r *Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Fastly AI Runtime Control provider connection, which holds the credentials and allowed models used to send requests to an AI model provider.",
		Version:     currentSchemaVersion,
		Attributes:  ResourceAttributes(),
	}
}

func (r *Resource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = resourceidentity.AIRuntimeControlObjectSchema()
}

func (r *Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	data, diags := fastlyclient.FromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || data == nil {
		return
	}

	r.client = data.Client
}

func (r *Resource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.AuthType.IsUnknown() || config.Authentication.IsUnknown() {
		return
	}

	authType := AuthTypeAPIKey
	if !config.AuthType.IsNull() {
		authType = config.AuthType.ValueString()
	}

	auth, diags := config.GetAuthentication(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(validateAuthFields(authType, config.Name, config.BaseURL, config.Region, auth)...)
}

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input, diags := BuildCreateInput(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Credentials are deliberately left out of this log line.
	tflog.Debug(ctx, "Creating Fastly AI Runtime Control provider connection", map[string]any{
		"name":      plan.Name.ValueString(),
		"auth_type": plan.AuthType.ValueString(),
	})

	pc, err := providerconnection.Create(ctx, r.client, input)
	if err != nil {
		resp.Diagnostics.AddError("Error creating AI Runtime Control provider connection", err.Error())
		return
	}

	state, diags := FlattenToModel(ctx, pc, plan.Authentication)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlObject(state.ID))
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()

	tflog.Debug(ctx, "Reading Fastly AI Runtime Control provider connection", map[string]any{"id": id})

	pc, err := providerconnection.Get(ctx, r.client, BuildGetInput(id))
	if err != nil {
		if errors.IsNotFound(err) {
			tflog.Warn(ctx, "AI Runtime Control provider connection not found, removing from state", map[string]any{"id": id})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading AI Runtime Control provider connection", err.Error())
		return
	}

	if pc.DeletedAt != nil {
		tflog.Warn(ctx, "AI Runtime Control provider connection deleted, removing from state", map[string]any{"id": id})
		resp.State.RemoveResource(ctx)
		return
	}

	newState, diags := FlattenToModel(ctx, pc, state.Authentication)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlObject(newState.ID))
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()

	input, diags := BuildUpdateInput(ctx, id, plan, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating Fastly AI Runtime Control provider connection", map[string]any{"id": id})

	pc, err := providerconnection.Update(ctx, r.client, input)
	if err != nil {
		resp.Diagnostics.AddError("Error updating AI Runtime Control provider connection", err.Error())
		return
	}

	newState, diags := FlattenToModel(ctx, pc, plan.Authentication)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlObject(newState.ID))
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()

	tflog.Debug(ctx, "Deleting Fastly AI Runtime Control provider connection", map[string]any{"id": id})

	err := providerconnection.Delete(ctx, r.client, BuildDeleteInput(id))
	if err != nil && !errors.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting AI Runtime Control provider connection", err.Error())
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resourceidentity.ImportAIRuntimeControlObject(ctx, req, resp)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
