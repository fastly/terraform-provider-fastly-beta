package airuntimecontrolvirtualkeyfailoverpolicy

import (
	"context"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resourceidentity"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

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
	resp.TypeName = req.ProviderTypeName + "_ai_runtime_control_virtual_key_failover_policy"
}

func (r *Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the failover policy of a Fastly AI Runtime Control virtual key: the ordered provider connections requests are sent to, and the conditions that trigger failover to the next one.",
		Attributes:  ResourceAttributes(),
		Blocks:      ResourceBlocks(),
	}
}

func (r *Resource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = resourceidentity.AIRuntimeControlFailoverPolicySchema()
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

	state, ok := r.put(ctx, plan, "creating", &resp.Diagnostics)
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlFailoverPolicy(state.KeyID))
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	keyID := state.KeyID.ValueString()

	tflog.Debug(ctx, "Reading Fastly AI Runtime Control virtual key failover policy", map[string]any{"key_id": keyID})

	policy, err := key.GetFailoverPolicy(ctx, r.client, BuildGetInput(keyID))
	if err != nil {
		if errors.IsNotFound(err) {
			tflog.Warn(ctx, "AI Runtime Control virtual key failover policy not found, removing from state", map[string]any{"key_id": keyID})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading AI Runtime Control virtual key failover policy", err.Error())
		return
	}

	newState := FlattenToModel(keyID, policy)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlFailoverPolicy(newState.KeyID))
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, ok := r.put(ctx, plan, "updating", &resp.Diagnostics)
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resourceidentity.Set(ctx, resp.Identity, &resp.Diagnostics, resourceidentity.AIRuntimeControlFailoverPolicy(state.KeyID))
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	keyID := state.KeyID.ValueString()

	tflog.Debug(ctx, "Resetting Fastly AI Runtime Control virtual key failover policy", map[string]any{"key_id": keyID})

	_, err := key.UpdateFailoverPolicy(ctx, r.client, BuildResetInput(keyID))
	if err != nil && !errors.IsNotFound(err) {
		resp.Diagnostics.AddError("Error resetting AI Runtime Control virtual key failover policy", err.Error())
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resourceidentity.ImportAIRuntimeControlFailoverPolicy(ctx, req, resp)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key_id"), req.ID)...)
}

func (r *Resource) put(ctx context.Context, plan Model, verb string, diags *diag.Diagnostics) (Model, bool) {
	keyID := plan.KeyID.ValueString()

	tflog.Debug(ctx, "Setting Fastly AI Runtime Control virtual key failover policy", map[string]any{"key_id": keyID})

	policy, err := key.UpdateFailoverPolicy(ctx, r.client, BuildPutInput(keyID, plan))
	if err != nil {
		diags.AddError("Error "+verb+" AI Runtime Control virtual key failover policy", err.Error())
		return Model{}, false
	}

	return FlattenToModel(keyID, policy), true
}
