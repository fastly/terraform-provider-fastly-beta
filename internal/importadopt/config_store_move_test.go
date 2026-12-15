package importadopt_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/stretchr/testify/require"
)

func TestConfigStoreMovedInventoryDriftDiagnostic(t *testing.T) {
	server := newServer(t, &fakeAPI{members: []string{"customer-key"}})
	const target = "fastly_configstore_items"
	moved, err := server.MoveResourceState(t.Context(), &tfprotov6.MoveResourceStateRequest{
		SourceProviderAddress: "registry.terraform.io/fastly/fastly",
		SourceTypeName:        "fastly_configstore_entries",
		SourceState: &tfprotov6.RawState{JSON: []byte(`{
			"id":"store/entries","store_id":"store","manage_entries":true,
			"entries":{"customer-key":"private-old-value"}
		}`)},
		TargetTypeName: target,
	})
	require.NoError(t, err)
	requireNoErrors(t, moved.Diagnostics)
	read, err := server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{
		TypeName: target, CurrentState: moved.TargetState, Private: moved.TargetPrivate,
	})
	require.NoError(t, err)
	require.Len(t, read.Diagnostics, 1)
	d := read.Diagnostics[0]
	require.Equal(t, tfprotov6.DiagnosticSeverityError, d.Severity)
	require.Equal(t, "Config Store changed during migration", d.Summary)
	require.Contains(t, d.Detail, "Config Store ID and its managed keys and values")
	require.NotContains(t, d.Detail, "customer-key")
	require.NotContains(t, d.Detail, "private-old-value")
}
