package legacystate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// MoveGuard protects a resource until its first state-only migration plan.
type MoveGuard struct{ key, label, members string }

var (
	DictionaryMove  = MoveGuard{key: "fastly_dictionary_items_upgrade", label: "Dictionary", members: "managed keys and values"}
	CDNACLMove      = MoveGuard{key: "fastly_cdn_acl_entries_move", label: "CDN ACL", members: "managed entry IDs, IP addresses, subnets, comments and negation settings"}
	ComputeACLMove  = MoveGuard{key: "fastly_compute_acl_move", label: "Compute ACL", members: "managed prefixes and actions"}
	ConfigStoreMove = MoveGuard{key: "fastly_configstore_move", label: "Config Store", members: "managed keys and values"}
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

// AddDriftError names the identity and managed data to verify without printing their values.
func (g MoveGuard) AddDriftError(diags *diag.Diagnostics) {
	diags.AddError(g.label+" changed during migration",
		"Refresh the original SDKv2 configuration and verify the "+g.label+" ID and its "+g.members+". Retry from a clean legacy plan.")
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
			g.AddDriftError(&resp.Diagnostics)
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

// MarkRefreshed protects the first plan following a verified same-type upgrade.
func (g MoveGuard) MarkRefreshed(ctx context.Context, resp *resource.ReadResponse) {
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Private == nil {
		resp.Diagnostics.AddError("Missing "+g.label+" migration data", "Cannot persist the initial migration check.")
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, g.key, []byte(moveRefreshed))...)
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
