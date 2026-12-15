package cdnaclentries

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type preserveEntryIDsModifier struct{}

func (m preserveEntryIDsModifier) Description(_ context.Context) string {
	return "Preserves entry IDs from state when entries match by content."
}

func (m preserveEntryIDsModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m preserveEntryIDsModifier) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() {
		return
	}

	var stateEntries []EntryModel
	var planEntries []EntryModel

	diags := req.StateValue.ElementsAs(ctx, &stateEntries, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags = req.PlanValue.ElementsAs(ctx, &planEntries, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	stateByContent := make(map[string]string)
	for _, entry := range stateEntries {
		if entry.ID.IsNull() || entry.ID.IsUnknown() {
			continue
		}
		key := plannedEntryContentKey(entry)
		stateByContent[key] = entry.ID.ValueString()
	}

	modified := false
	for i := range planEntries {
		if !planEntries[i].ID.IsUnknown() {
			continue
		}

		key := plannedEntryContentKey(planEntries[i])
		if existingID, found := stateByContent[key]; found {
			planEntries[i].ID = types.StringValue(existingID)
			modified = true
		}
	}

	if !modified {
		return
	}

	updatedSet, diags := types.SetValueFrom(ctx, req.PlanValue.ElementType(ctx), planEntries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.PlanValue = updatedSet
}
