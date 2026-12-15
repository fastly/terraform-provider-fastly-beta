package servicedictionaryitems

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
	"github.com/fastly/terraform-provider-fastly-beta/internal/importadopt"
	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"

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
	_ resource.ResourceWithConfigure   = &Resource{}
	_ resource.ResourceWithImportState = &Resource{}
)

type Resource struct {
	client *fastly.Client
}

type Model struct {
	LegacyOwnership types.Bool   `tfsdk:"legacy_manage_items"`
	ID              types.String `tfsdk:"id"`
	ServiceID       types.String `tfsdk:"service_id"`
	DictionaryID    types.String `tfsdk:"dictionary_id"`
	Items           types.Map    `tfsdk:"items"`
}

func NewResource() resource.Resource {
	return &Resource{}
}

func (r *Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_dictionary_items"
}

func (r *Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 1,
		Description: "Manages key-value items in a Fastly Dictionary. Terraform manages only the keys declared in the items map and leaves other Dictionary items unchanged.\n\n" +
			"`write_only` dictionaries are not supported: their items cannot be read back, so drift cannot be detected or reconciled.",
		Attributes: ResourceAttributes(),
	}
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

	desired := expandItems(ctx, plan.Items, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := plan.ServiceID.ValueString()
	dictionaryID := plan.DictionaryID.ValueString()
	tflog.Debug(ctx, "Creating Fastly Dictionary items", map[string]any{
		"service_id":    serviceID,
		"dictionary_id": dictionaryID,
		"count":         len(desired),
	})

	remote, err := r.listItems(ctx, serviceID, dictionaryID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Dictionary items before create", err.Error())
		return
	}

	operations := buildBatchOperations(remote, nil, desired)
	if err := r.executeBatchOperations(ctx, serviceID, dictionaryID, operations); err != nil {
		resp.Diagnostics.AddError(
			"Error creating Dictionary items",
			fmt.Sprintf("Service %s, Dictionary %s: %s", serviceID, dictionaryID, err),
		)
		return
	}

	plan.ID = types.StringValue(resourceID(serviceID, dictionaryID))
	plan.LegacyOwnership = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.LegacyOwnership.IsNull() && !state.LegacyOwnership.ValueBool() {
		// A forget can be refreshed before Terraform discards the address.
		// Retain the marker so a retained declaration cannot acquire the keys.
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	serviceID := state.ServiceID.ValueString()
	dictionaryID := state.DictionaryID.ValueString()
	tflog.Debug(ctx, "Reading Fastly Dictionary items", map[string]any{
		"service_id":    serviceID,
		"dictionary_id": dictionaryID,
	})

	remote, err := r.listItems(ctx, serviceID, dictionaryID)
	if err != nil {
		if errors.IsNotFound(err) && state.LegacyOwnership.IsNull() {
			tflog.Warn(ctx, "Dictionary not found, removing Dictionary items from state", map[string]any{
				"service_id":    serviceID,
				"dictionary_id": dictionaryID,
			})
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError("Error reading Dictionary items", err.Error())
		return
	}

	if state.LegacyOwnership.ValueBool() {
		owned := expandItems(ctx, state.Items, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if !maps.Equal(owned, remote) {
			legacystate.DictionaryMove.AddDriftError(&resp.Diagnostics)
			return
		}
		state.LegacyOwnership = types.BoolNull()
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		legacystate.DictionaryMove.MarkRefreshed(ctx, resp)
		return
	}
	defer legacystate.DictionaryMove.CheckRefresh(ctx, req, resp)
	adoptAll, diags := importadopt.Consume(ctx, req.Private, resp.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Import adopts every existing item. Ordinary refreshes read only keys this
	// resource already owns, so undeclared items never enter state.
	if adoptAll {
		state.Items = flattenItems(ctx, remote, &resp.Diagnostics)
	} else {
		managed := expandItems(ctx, state.Items, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Items = flattenItems(ctx, filterManagedRemoteItems(remote, managed), &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	state.ID = types.StringValue(resourceID(serviceID, dictionaryID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.LegacyOwnership.IsNull() {
		resp.Diagnostics.AddError("Dictionary migration pending", "Review a refreshed migration plan before changing dictionary items.")
		return
	}

	desired := expandItems(ctx, plan.Items, &resp.Diagnostics)
	currentManaged := expandItems(ctx, state.Items, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := plan.ServiceID.ValueString()
	dictionaryID := plan.DictionaryID.ValueString()
	tflog.Debug(ctx, "Updating Fastly Dictionary items", map[string]any{
		"service_id":    serviceID,
		"dictionary_id": dictionaryID,
		"count":         len(desired),
	})

	remote, err := r.listItems(ctx, serviceID, dictionaryID)
	if err != nil {
		if errors.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading Dictionary items before update", err.Error())
		return
	}

	operations := buildBatchOperations(remote, currentManaged, desired)
	if err := r.executeBatchOperations(ctx, serviceID, dictionaryID, operations); err != nil {
		resp.Diagnostics.AddError(
			"Error updating Dictionary items",
			fmt.Sprintf("Service %s, Dictionary %s: %s", serviceID, dictionaryID, err),
		)
		return
	}

	plan.ID = types.StringValue(resourceID(serviceID, dictionaryID))
	plan.LegacyOwnership = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.LegacyOwnership.IsNull() {
		resp.Diagnostics.AddError("Dictionary migration pending", "Review a refreshed migration plan before changing dictionary items.")
		return
	}

	managed := expandItems(ctx, state.Items, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := state.ServiceID.ValueString()
	dictionaryID := state.DictionaryID.ValueString()
	tflog.Debug(ctx, "Deleting Fastly Dictionary items", map[string]any{
		"service_id":    serviceID,
		"dictionary_id": dictionaryID,
		"count":         len(managed),
	})

	remote, err := r.listItems(ctx, serviceID, dictionaryID)
	if err != nil {
		if errors.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error reading Dictionary items before delete", err.Error())
		return
	}

	operations := buildBatchOperations(remote, managed, nil)
	if err := r.executeBatchOperations(ctx, serviceID, dictionaryID, operations); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting Dictionary items",
			fmt.Sprintf("Service %s, Dictionary %s: %s", serviceID, dictionaryID, err),
		)
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceID, dictionaryID, ok := strings.Cut(req.ID, "/")
	if !ok || serviceID == "" || dictionaryID == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Invalid id: %s. The ID should be in the format <service_id>/<dictionary_id>", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), resourceID(serviceID, dictionaryID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_id"), serviceID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dictionary_id"), dictionaryID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(importadopt.Mark(ctx, resp.Private)...)
}

func (r *Resource) listItems(ctx context.Context, serviceID, dictionaryID string) (map[string]string, error) {
	items, err := r.client.ListDictionaryItems(ctx, &fastly.ListDictionaryItemsInput{
		ServiceID:    serviceID,
		DictionaryID: dictionaryID,
	})
	if err != nil {
		return nil, err
	}

	result := make(map[string]string, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		result[fastly.ToValue(item.ItemKey)] = fastly.ToValue(item.ItemValue)
	}
	return result, nil
}

func (r *Resource) executeBatchOperations(ctx context.Context, serviceID, dictionaryID string, operations []*fastly.BatchDictionaryItem) error {
	batchSize := fastly.BatchModifyMaximumOperations

	for i := 0; i < len(operations); i += batchSize {
		j := min(i+batchSize, len(operations))

		if err := r.client.BatchModifyDictionaryItems(ctx, &fastly.BatchModifyDictionaryItemsInput{
			ServiceID:    serviceID,
			DictionaryID: dictionaryID,
			Items:        operations[i:j],
		}); err != nil {
			return err
		}
	}

	return nil
}

func expandItems(ctx context.Context, value types.Map, diags *diag.Diagnostics) map[string]string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	var result map[string]string
	diags.Append(value.ElementsAs(ctx, &result, false)...)
	return result
}

func flattenItems(ctx context.Context, items map[string]string, diags *diag.Diagnostics) types.Map {
	value, valueDiags := types.MapValueFrom(ctx, types.StringType, items)
	diags.Append(valueDiags...)
	return value
}

// filterManagedRemoteItems returns only remote keys already owned by this
// Terraform resource. Undeclared Dictionary items are intentionally ignored.
func filterManagedRemoteItems(remote, managed map[string]string) map[string]string {
	result := make(map[string]string, len(managed))
	for key := range managed {
		if value, ok := remote[key]; ok {
			result[key] = value
		}
	}
	return result
}

// buildBatchOperations reconciles Terraform-owned keys against current Fastly
// state. currentManaged determines which keys Terraform may delete; remote keys
// that have never been managed by this resource are left untouched.
func buildBatchOperations(remote, currentManaged, desired map[string]string) []*fastly.BatchDictionaryItem {
	var operations []*fastly.BatchDictionaryItem

	deleteKeys := make([]string, 0)
	for key := range currentManaged {
		if _, stillDesired := desired[key]; stillDesired {
			continue
		}
		if _, exists := remote[key]; exists {
			deleteKeys = append(deleteKeys, key)
		}
	}
	sort.Strings(deleteKeys)
	for _, key := range deleteKeys {
		operations = append(operations, &fastly.BatchDictionaryItem{
			Operation: new(fastly.DeleteBatchOperation),
			ItemKey:   new(key),
		})
	}

	desiredKeys := make([]string, 0, len(desired))
	for key := range desired {
		desiredKeys = append(desiredKeys, key)
	}
	sort.Strings(desiredKeys)

	for _, key := range desiredKeys {
		value := desired[key]
		remoteValue, exists := remote[key]

		switch {
		case !exists:
			operations = append(operations, &fastly.BatchDictionaryItem{
				Operation: new(fastly.CreateBatchOperation),
				ItemKey:   new(key),
				ItemValue: new(value),
			})
		case remoteValue != value:
			operations = append(operations, &fastly.BatchDictionaryItem{
				Operation: new(fastly.UpdateBatchOperation),
				ItemKey:   new(key),
				ItemValue: new(value),
			})
		}
	}

	return operations
}

func resourceID(serviceID, dictionaryID string) string {
	return fmt.Sprintf("%s/%s", serviceID, dictionaryID)
}
