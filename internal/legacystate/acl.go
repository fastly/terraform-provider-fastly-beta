package legacystate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

const (
	aclMoveKey   = "fastly_compute_acl_move"
	aclPending   = `"pending"`
	aclRefreshed = `"refreshed"`
)

// MarkACLMove distinguishes the initial migration from ordinary drift repair.
// This key is independent of the import-only adoption marker.
func MarkACLMove(ctx context.Context, resp *resource.MoveStateResponse) {
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.TargetPrivate == nil {
		resp.Diagnostics.AddError("Missing Compute ACL migration data", "Cannot protect the initial state move.")
		return
	}
	resp.Diagnostics.Append(resp.TargetPrivate.SetKey(ctx, aclMoveKey, []byte(aclPending))...)
}

// CheckACLRefresh runs after Read has filtered out unowned prefixes. The first
// refresh must preserve the moved state. Retire the marker on the next refresh
// so drift after the saved move can be reconciled as usual.
func CheckACLRefresh(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if req.Private == nil || resp.Diagnostics.HasError() {
		return
	}
	stage, diags := req.Private.GetKey(ctx, aclMoveKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(stage) == 0 {
		return
	}
	var next []byte
	switch string(stage) {
	case aclPending:
		if !req.State.Raw.Equal(resp.State.Raw) {
			resp.Diagnostics.AddError("Compute ACL changed during migration",
				"Refresh the original SDKv2 configuration and review the ACL and its managed entries. Retry from a clean legacy plan.")
			return
		}
		next = []byte(aclRefreshed)
	case aclRefreshed:
		// A successful no-op move may persist the private data from Read.
	default:
		resp.Diagnostics.AddError("Unexpected Compute ACL migration data", "Check the source state and provider version before retrying.")
		return
	}
	if resp.Private == nil {
		resp.Diagnostics.AddError("Missing Compute ACL migration data", "Cannot persist the result of the initial refresh.")
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, aclMoveKey, next)...)
}

// CheckACLPlan prevents a move from also renaming an ACL, replacing it or
// changing its owned prefixes. In particular, do not accept a skipped refresh.
func CheckACLPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Private == nil || resp.Diagnostics.HasError() {
		return
	}
	stage, diags := req.Private.GetKey(ctx, aclMoveKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(stage) == 0 {
		return
	}
	if string(stage) != aclRefreshed || !req.State.Raw.Equal(req.Plan.Raw) {
		resp.Diagnostics.AddError("Unsafe Compute ACL migration",
			"Run a full plan with refresh enabled. The ACL and its managed entries must match the moved state. Make configuration changes separately after migration.")
	}
}
