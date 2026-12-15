package airuntimecontrolvirtualkey

import (
	"context"
	"fmt"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resourceidentity"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

const typeNameSuffix = "_ai_runtime_control_virtual_key"

var (
	_ resource.Resource                = &Resource{}
	_ resource.ResourceWithConfigure   = &Resource{}
	_ resource.ResourceWithImportState = &Resource{}
	_ resource.ResourceWithIdentity    = &Resource{}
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
		Description: "Manages a Fastly AI Runtime Control virtual key, which clients use to authenticate requests sent through AI Runtime Control.",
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

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input, err := BuildCreateInput(plan)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("expires_at"), "Invalid expires_at", err.Error())
		return
	}

	tflog.Debug(ctx, "Creating Fastly AI Runtime Control virtual key", map[string]any{
		"name":     plan.Name.ValueString(),
		"provider": plan.ProviderName.ValueString(),
	})

	created, err := key.Create(ctx, r.client, input)
	if err != nil {
		resp.Diagnostics.AddError("Error creating AI Runtime Control virtual key", err.Error())
		return
	}

	// The access token is only returned here, so state is saved at every
	// error return below to keep it and the key from being lost.
	plan.Authentication = NewAuthenticationObject(created.AccessToken)
	saveCreateFailure := func(summary, detail string) {
		resp.Diagnostics.AddError(summary, detail)
		partial := partialCreateState(created, plan)
		resp.Diagnostics.Append(resp.State.Set(ctx, &partial)...)
		resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlObject(partial.ID))
	}

	if created.AccessToken == "" {
		saveCreateFailure("AI Runtime Control virtual key created without an access token",
			fmt.Sprintf("Virtual key %s was created, but the API returned no access token. Terraform will replace the key on the next apply.", created.ID))
		return
	}

	spendLimitFailed := false
	if plan.SpendLimitEnabled.ValueBool() {
		if _, err := key.Update(ctx, r.client, BuildEnableSpendLimitInput(created.ID)); err != nil {
			spendLimitFailed = true
			resp.Diagnostics.AddWarning(
				"Virtual key created without a spend limit",
				fmt.Sprintf("Virtual key %s was created, but spend_limit_enabled couldn't be turned on. Run terraform apply again to retry.\n\n%s", created.ID, err),
			)
		}
	}

	vk, err := key.Get(ctx, r.client, BuildGetInput(created.ID))
	if err != nil {
		saveCreateFailure("Error reading AI Runtime Control virtual key after create",
			fmt.Sprintf("Virtual key %s was created, but couldn't be read back. Terraform will replace the key on the next apply.\n\n%s", created.ID, err))
		return
	}

	state := FlattenToModel(vk, plan)
	// Saving the remote value would fail the apply and taint the key, which
	// would replace it and its access token. The planned value is saved
	// instead, so the next refresh detects the drift and retries in place.
	if spendLimitFailed {
		state.SpendLimitEnabled = plan.SpendLimitEnabled
	}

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

	tflog.Debug(ctx, "Reading Fastly AI Runtime Control virtual key", map[string]any{"id": id})

	vk, err := key.Get(ctx, r.client, BuildGetInput(id))
	if err != nil {
		if errors.IsNotFound(err) {
			tflog.Warn(ctx, "AI Runtime Control virtual key not found, removing from state", map[string]any{"id": id})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading AI Runtime Control virtual key", err.Error())
		return
	}

	// Virtual keys are soft deleted, so a deleted key may still be returned
	// rather than 404ing.
	if vk.DeletedAt != nil {
		tflog.Warn(ctx, "AI Runtime Control virtual key deleted, removing from state", map[string]any{"id": id})
		resp.State.RemoveResource(ctx)
		return
	}

	newState := FlattenToModel(vk, state)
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

	input, err := BuildUpdateInput(id, plan, state)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("expires_at"), "Invalid expires_at", err.Error())
		return
	}

	tflog.Debug(ctx, "Updating Fastly AI Runtime Control virtual key", map[string]any{"id": id})

	if _, err := key.Update(ctx, r.client, input); err != nil {
		resp.Diagnostics.AddError("Error updating AI Runtime Control virtual key", err.Error())
		return
	}

	vk, err := key.Get(ctx, r.client, BuildGetInput(id))
	if err != nil {
		resp.Diagnostics.AddError("Error reading AI Runtime Control virtual key after update", err.Error())
		return
	}

	prior := plan
	prior.Authentication = state.Authentication
	newState := FlattenToModel(vk, prior)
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

	tflog.Debug(ctx, "Deleting Fastly AI Runtime Control virtual key", map[string]any{"id": id})

	err := key.Delete(ctx, r.client, BuildDeleteInput(id))
	if err != nil && !errors.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting AI Runtime Control virtual key", err.Error())
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resourceidentity.ImportAIRuntimeControlObject(ctx, req, resp)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
