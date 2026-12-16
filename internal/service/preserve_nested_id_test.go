// Copyright 2026 Fastly, Inc. All rights reserved.

package service

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var testNestedElemTypes = map[string]attr.Type{
	"name":   types.StringType,
	"obj_id": types.StringType,
	"flag":   types.BoolType,
}

var testNestedObjType = types.ObjectType{AttrTypes: testNestedElemTypes}

func testNestedObj(t *testing.T, name, id types.String, flag types.Bool) types.Object {
	t.Helper()

	obj, diags := types.ObjectValue(testNestedElemTypes, map[string]attr.Value{
		"name":   name,
		"obj_id": id,
		"flag":   flag,
	})
	if diags.HasError() {
		t.Fatalf("types.ObjectValue() failed: %v", diags)
	}
	return obj
}

func testNestedList(t *testing.T, elems ...attr.Value) types.List {
	t.Helper()

	list, diags := types.ListValue(testNestedObjType, elems)
	if diags.HasError() {
		t.Fatalf("types.ListValue() failed: %v", diags)
	}
	return list
}

func requireListIDs(t *testing.T, list types.List, want []types.String) {
	t.Helper()

	elems := list.Elements()
	if len(elems) != len(want) {
		t.Fatalf("len(elems) = %d, want %d", len(elems), len(want))
	}
	for i := 0; i < len(elems) && i < len(want); i++ {
		elem := elems[i]
		obj, ok := elem.(types.Object)
		if !ok {
			t.Fatalf("elem[%d] type = %T, want types.Object", i, elem)
		}
		if obj.IsNull() || obj.IsUnknown() {
			t.Fatalf("elem[%d] is null or unknown, want known object", i)
		}
		got, ok := obj.Attributes()["obj_id"].(types.String)
		if !ok {
			t.Fatalf("elem[%d].obj_id type = %T, want types.String", i, obj.Attributes()["obj_id"])
		}
		if !got.Equal(want[i]) {
			t.Errorf("elem[%d].obj_id = %s, want %s", i, got, want[i])
		}
	}
}

func TestPreserveNestedIDByNameDescription(t *testing.T) {
	t.Parallel()

	m := PreserveNestedIDByName("acl_id", nil)
	ctx := t.Context()
	if got := m.Description(ctx); got == "" || got != m.MarkdownDescription(ctx) {
		t.Fatalf("Description() = %q, MarkdownDescription() = %q", got, m.MarkdownDescription(ctx))
	}
}

func TestPreserveNestedIDByName(t *testing.T) {
	t.Parallel()

	flagGuard := func(stateObj, planObj types.Object) bool {
		s, sOK := stateObj.Attributes()["flag"].(types.Bool)
		p, pOK := planObj.Attributes()["flag"].(types.Bool)
		if !sOK || !pOK || s.IsNull() || s.IsUnknown() || p.IsNull() || p.IsUnknown() {
			return false
		}
		return s.ValueBool() == p.ValueBool()
	}

	tests := []struct {
		name        string
		canPreserve func(stateObj, planObj types.Object) bool
		state       types.List
		plan        types.List
		wantPlan    func(t *testing.T, got types.List)
	}{
		{
			name:  "create with null state leaves plan IDs unknown",
			state: types.ListNull(testNestedObjType),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown()})
			},
		},
		{
			name: "destroy with null plan is a no-op",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: types.ListNull(testNestedObjType),
			wantPlan: func(t *testing.T, got types.List) {
				if !got.IsNull() {
					t.Fatalf("expected null plan, got %s", got)
				}
			},
		},
		{
			name:  "unknown state list is a no-op",
			state: types.ListUnknown(testNestedObjType),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown()})
			},
		},
		{
			name: "unknown plan list is a no-op",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: types.ListUnknown(testNestedObjType),
			wantPlan: func(t *testing.T, got types.List) {
				if !got.IsUnknown() {
					t.Fatalf("expected unknown plan, got %s", got)
				}
			},
		},
		{
			name:  "empty state list leaves plan IDs unknown",
			state: testNestedList(t),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown()})
			},
		},
		{
			name: "empty plan list stays empty",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: testNestedList(t),
			wantPlan: func(t *testing.T, got types.List) {
				if len(got.Elements()) != 0 {
					t.Fatalf("expected empty plan, got %d elements", len(got.Elements()))
				}
			},
		},
		{
			name: "unchanged single element preserves ID",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringValue("id-a")})
			},
		},
		{
			name: "reordered elements preserve each ID by name",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("b"), types.StringValue("id-b"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("b"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringValue("id-b"), types.StringValue("id-a")})
			},
		},
		{
			name: "prepended element stays unknown while existing sibling preserves ID",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("new"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringValue("id-a")})
			},
		},
		{
			name: "deleting first element preserves second element ID",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("b"), types.StringValue("id-b"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("b"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringValue("id-b")})
			},
		},
		{
			name: "renamed element stays unknown while unchanged sibling preserves ID",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("b"), types.StringValue("id-b"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a2"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("b"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringValue("id-b")})
			},
		},
		{
			name: "unknown and null object elements in state and plan are skipped while known sibling preserves ID",
			state: testNestedList(t,
				types.ObjectUnknown(testNestedElemTypes),
				types.ObjectNull(testNestedElemTypes),
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				types.ObjectUnknown(testNestedElemTypes),
				types.ObjectNull(testNestedElemTypes),
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				elems := got.Elements()
				if len(elems) != 3 {
					t.Fatalf("len(elems) = %d, want 3", len(elems))
				}
				if !elems[0].IsUnknown() {
					t.Errorf("elems[0] expected unknown, got %s", elems[0])
				}
				if !elems[1].IsNull() {
					t.Errorf("elems[1] expected null, got %s", elems[1])
				}
				obj := elems[2].(types.Object)
				if gotID := obj.Attributes()["obj_id"].(types.String); !gotID.Equal(types.StringValue("id-a")) {
					t.Errorf("elems[2].obj_id = %s, want id-a", gotID)
				}
			},
		},
		{
			name: "unknown or empty name stays unknown while valid sibling preserves ID",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue(""), types.StringValue("id-empty"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-a"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringUnknown(), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue(""), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("a"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringUnknown(), types.StringValue("id-a")})
			},
		},
		{
			name: "duplicate name in state prevents preservation",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("dup"), types.StringValue("id-1"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("dup"), types.StringValue("id-2"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("ok"), types.StringValue("id-ok"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("dup"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("ok"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringValue("id-ok")})
			},
		},
		{
			name: "duplicate name in plan prevents preservation",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("dup"), types.StringValue("id-1"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("ok"), types.StringValue("id-ok"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("dup"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("dup"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("ok"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringUnknown(), types.StringValue("id-ok")})
			},
		},
		{
			name: "null unknown or empty state ID is not preserved",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("null_id"), types.StringNull(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("unknown_id"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("empty_id"), types.StringValue(""), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("null_id"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("unknown_id"), types.StringUnknown(), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("empty_id"), types.StringUnknown(), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringUnknown(), types.StringUnknown(), types.StringUnknown()})
			},
		},
		{
			name: "already known plan ID is left untouched",
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-state"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("a"), types.StringValue("id-plan"), types.BoolValue(false)),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{types.StringValue("id-plan")})
			},
		},
		{
			name:        "canPreserve guard filters per element",
			canPreserve: flagGuard,
			state: testNestedList(t,
				testNestedObj(t, types.StringValue("keep"), types.StringValue("id-keep"), types.BoolValue(true)),
				testNestedObj(t, types.StringValue("recreate"), types.StringValue("id-recreate"), types.BoolValue(false)),
				testNestedObj(t, types.StringValue("unknown_flag"), types.StringValue("id-unk"), types.BoolValue(false)),
			),
			plan: testNestedList(t,
				testNestedObj(t, types.StringValue("keep"), types.StringUnknown(), types.BoolValue(true)),
				testNestedObj(t, types.StringValue("recreate"), types.StringUnknown(), types.BoolValue(true)),
				testNestedObj(t, types.StringValue("unknown_flag"), types.StringUnknown(), types.BoolUnknown()),
			),
			wantPlan: func(t *testing.T, got types.List) {
				requireListIDs(t, got, []types.String{
					types.StringValue("id-keep"),
					types.StringUnknown(),
					types.StringUnknown(),
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := PreserveNestedIDByName("obj_id", tt.canPreserve)
			resp := &planmodifier.ListResponse{PlanValue: tt.plan}
			m.PlanModifyList(t.Context(), planmodifier.ListRequest{
				StateValue: tt.state,
				PlanValue:  tt.plan,
			}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("PlanModifyList() returned diagnostics: %v", resp.Diagnostics)
			}
			tt.wantPlan(t, resp.PlanValue)
		})
	}
}
