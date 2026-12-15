package importadopt_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/stretchr/testify/require"
)

func TestComputeACLMoveGuardsOnlyInitialTransition(t *testing.T) {
	c := collectionCases[0]
	const owned, external = "192.0.2.1", "198.51.100.1"
	api := &fakeAPI{members: []string{external}}
	server := newServer(t, api)
	moved, err := server.MoveResourceState(t.Context(), &tfprotov6.MoveResourceStateRequest{
		SourceProviderAddress: "registry.terraform.io/fastly/fastly",
		SourceTypeName:        "fastly_compute_acl_entries",
		SourceState: &tfprotov6.RawState{JSON: []byte(`{
			"id":"cacl/entries","compute_acl_id":"cacl","manage_entries":true,
			"entries":{"192.0.2.1/32":"ALLOW"}
		}`)},
		TargetTypeName: c.typeName,
	})
	require.NoError(t, err)
	requireNoErrors(t, moved.Diagnostics)
	require.NotEmpty(t, moved.TargetPrivate)
	checkError := func(diags []*tfprotov6.Diagnostic, want string) {
		t.Helper()
		for _, d := range diags {
			if d.Severity == tfprotov6.DiagnosticSeverityError && d.Summary == want {
				return
			}
		}
		t.Fatalf("expected %q, got %v", want, diags)
	}

	// Losing an owned prefix during the first refresh must stop migration.
	missing, err := server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{
		TypeName: c.typeName, CurrentState: moved.TargetState, Private: moved.TargetPrivate,
	})
	require.NoError(t, err)
	checkError(missing.Diagnostics, "Compute ACL changed during migration")
	require.Contains(t, missing.Diagnostics[0].Detail, "Compute ACL ID and its managed prefixes and actions")

	api.members = []string{owned, external}
	first := read(t, server, c, moved.TargetState, moved.TargetPrivate)
	require.Equal(t, keys(c, owned), members(t, c, first.NewState))
	plan := func(prior, proposed *tfprotov6.DynamicValue, private []byte) []*tfprotov6.Diagnostic {
		t.Helper()
		resp, err := server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
			TypeName: c.typeName, PriorState: prior, ProposedNewState: proposed,
			Config: proposed, PriorPrivate: private,
		})
		require.NoError(t, err)
		return resp.Diagnostics
	}
	requireNoErrors(t, plan(first.NewState, first.NewState, first.Private))
	changed := stateWith(t, c, c.owned(owned, external))
	checkError(plan(first.NewState, changed, first.Private), "Unsafe Compute ACL migration")
	checkError(plan(moved.TargetState, changed, moved.TargetPrivate), "Unsafe Compute ACL migration")

	// Normal drift repair and intentional edits are legal after the move.
	api.members = []string{external}
	next := read(t, server, c, first.NewState, first.Private)
	require.Empty(t, members(t, c, next.NewState))
	requireNoErrors(t, plan(next.NewState, first.NewState, next.Private))
}
