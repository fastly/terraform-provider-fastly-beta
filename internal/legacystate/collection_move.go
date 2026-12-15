package legacystate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// MoveGuard protects a resource until its first state-only migration plan.
type MoveGuard struct{ key, label string }

var (
	ComputeACLMove  = MoveGuard{"fastly_compute_acl_move", "Compute ACL"}
	ConfigStoreMove = MoveGuard{"fastly_configstore_move", "Config Store"}
)

const (
	movePending   = `"pending"`
	moveRefreshed = `"refreshed"`
)

// Mark distinguishes the initial migration from ordinary drift repair.
// This key is independent of the import-only adoption marker.
func (g MoveGuard) Mark(ctx context.Context, resp *resource.MoveStateResponse) {
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.TargetPrivate == nil {
		resp.Diagnostics.AddError("Missing "+g.label+" migration data", "Cannot protect the initial state move.")
		return
	}
	resp.Diagnostics.Append(resp.TargetPrivate.SetKey(ctx, g.key, []byte(movePending))...)
}

// Pending identifies the first refresh of newly moved state.
func (g MoveGuard) Pending(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) bool {
	if req.Private == nil {
		return false
	}
	stage, diags := req.Private.GetKey(ctx, g.key)
	resp.Diagnostics.Append(diags...)
	return string(stage) == movePending
}

// CheckRefresh runs after Read has filtered out unowned members. The first
// refresh must preserve the moved state. Retire the marker on the next refresh
// so drift after the saved move can be reconciled as usual.
func (g MoveGuard) CheckRefresh(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if req.Private == nil || resp.Diagnostics.HasError() {
		return
	}
	stage, diags := req.Private.GetKey(ctx, g.key)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(stage) == 0 {
		return
	}
	var next []byte
	switch string(stage) {
	case movePending:
		if !req.State.Raw.Equal(resp.State.Raw) {
			resp.Diagnostics.AddError(g.label+" changed during migration",
				"Refresh the original SDKv2 configuration and review the parent and its managed members. Retry from a clean legacy plan.")
			return
		}
		next = []byte(moveRefreshed)
	case moveRefreshed:
		// A successful no-op move may persist the private data from Read.
	default:
		resp.Diagnostics.AddError("Unexpected "+g.label+" migration data", "Check the source state and provider version before retrying.")
		return
	}
	if resp.Private == nil {
		resp.Diagnostics.AddError("Missing "+g.label+" migration data", "Cannot persist the result of the initial refresh.")
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, g.key, next)...)
}

// CheckPlan prevents a move from also replacing a resource or
// changing its owned prefixes. In particular, do not accept a skipped refresh.
func (g MoveGuard) CheckPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Private == nil || resp.Diagnostics.HasError() {
		return
	}
	stage, diags := req.Private.GetKey(ctx, g.key)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(stage) == 0 {
		return
	}
	if string(stage) != moveRefreshed || !req.State.Raw.Equal(req.Plan.Raw) {
		resp.Diagnostics.AddError("Unsafe "+g.label+" migration",
			"Run a full plan with refresh enabled. The resource and its managed members must match the moved state. Make configuration changes separately after migration.")
	}
}
