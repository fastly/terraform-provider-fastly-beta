// Copyright 2026 Fastly, Inc. All rights reserved.

package service

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// PreserveNestedIDByName returns a ListNestedBlock plan modifier that carries forward a
// computed string ID attribute from prior state when an element's identifying name matches
// uniquely across state and plan. When non-nil, canPreserve adds a resource-specific guard
// (for example, leaving a dictionary ID unknown when write_only changes and triggers a
// delete-and-recreate).
//
// Matching by name at the list level is required because the Plugin Framework pairs
// per-attribute plan modifiers inside a ListNestedBlock by list index, not by name.
func PreserveNestedIDByName(idAttr string, canPreserve func(stateObj, planObj types.Object) bool) planmodifier.List {
	return preserveNestedIDByNameModifier{
		idAttr:      idAttr,
		canPreserve: canPreserve,
	}
}

type preserveNestedIDByNameModifier struct {
	idAttr      string
	canPreserve func(stateObj, planObj types.Object) bool
}

func (m preserveNestedIDByNameModifier) Description(_ context.Context) string {
	return fmt.Sprintf("Preserves %s from prior state when a nested block matches by name.", m.idAttr)
}

func (m preserveNestedIDByNameModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m preserveNestedIDByNameModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}

	stateElems := req.StateValue.Elements()
	planElems := req.PlanValue.Elements()
	if len(stateElems) == 0 || len(planElems) == 0 {
		return
	}

	stateByName := make(map[string]types.Object, len(stateElems))
	stateCounts := make(map[string]int, len(stateElems))
	for _, elem := range stateElems {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		name, ok := obj.Attributes()["name"].(types.String)
		if !ok || name.IsNull() || name.IsUnknown() || name.ValueString() == "" {
			continue
		}
		key := name.ValueString()
		stateCounts[key]++
		stateByName[key] = obj
	}

	planCounts := make(map[string]int, len(planElems))
	for _, elem := range planElems {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		name, ok := obj.Attributes()["name"].(types.String)
		if !ok || name.IsNull() || name.IsUnknown() || name.ValueString() == "" {
			continue
		}
		planCounts[name.ValueString()]++
	}

	changed := false
	newElems := make([]attr.Value, len(planElems))
	for i, elem := range planElems {
		newElems[i] = elem

		planObj, ok := elem.(types.Object)
		if !ok || planObj.IsNull() || planObj.IsUnknown() {
			continue
		}

		// ObjectValue.Attributes returns a defensive copy, safe to update in place.
		attrs := planObj.Attributes()
		planID, ok := attrs[m.idAttr].(types.String)
		if !ok || !planID.IsUnknown() {
			continue
		}

		name, ok := attrs["name"].(types.String)
		if !ok || name.IsNull() || name.IsUnknown() || name.ValueString() == "" {
			continue
		}
		key := name.ValueString()
		if stateCounts[key] != 1 || planCounts[key] != 1 {
			continue
		}

		stateObj := stateByName[key]
		stateID, ok := stateObj.Attributes()[m.idAttr].(types.String)
		if !ok || stateID.IsNull() || stateID.IsUnknown() || stateID.ValueString() == "" {
			continue
		}

		if m.canPreserve != nil && !m.canPreserve(stateObj, planObj) {
			continue
		}

		attrs[m.idAttr] = stateID
		newObj, diags := types.ObjectValue(planObj.AttributeTypes(ctx), attrs)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		newElems[i] = newObj
		changed = true
	}

	if !changed {
		return
	}

	newList, diags := types.ListValue(req.PlanValue.ElementType(ctx), newElems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = newList
}
