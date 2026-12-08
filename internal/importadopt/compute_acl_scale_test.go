package importadopt_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestMovedEntriesPaginatedRefresh(t *testing.T) {
	const external = "198.51.100.0/24"
	remote := []map[string]string{{"prefix": external, "action": "ALLOW"}}
	want := make(map[string]string, 1000)
	for i := range 1000 {
		prefix := fmt.Sprintf("10.0.%d.%d/32", i/256, i%256)
		action := "BLOCK"
		if i%2 == 0 {
			action = "ALLOW"
		}
		want[prefix] = action
		remote = append(remote, map[string]string{"prefix": prefix, "action": action})
	}

	// Serve 100 prefixes per page. The last declared prefix is on page eleven.
	server := newServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/resources/acls/cacl/entries" {
			t.Errorf("unexpected Fastly request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		start := 0
		if cursor := r.URL.Query().Get("cursor"); cursor != "" {
			offset, err := strconv.Atoi(cursor)
			if err != nil || offset <= 0 || offset >= len(remote) || offset%100 != 0 {
				http.Error(w, "invalid cursor", http.StatusBadRequest)
				return
			}
			start = offset
		}
		end := min(start+100, len(remote))
		next := ""
		if end < len(remote) {
			next = strconv.Itoa(end)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"entries": remote[start:end],
			"meta":    map[string]string{"next_cursor": next},
		}); err != nil {
			t.Errorf("encode ACL page: %v", err)
		}
	}))
	c := collectionCases[0]
	require.Equal(t, "fastly_acl_entries", c.typeName)
	legacy, err := json.Marshal(map[string]any{"id": "cacl/entries", "compute_acl_id": "cacl", "manage_entries": true, "entries": want})
	require.NoError(t, err)
	moved, err := server.MoveResourceState(t.Context(), &tfprotov6.MoveResourceStateRequest{
		SourceProviderAddress: "registry.terraform.io/fastly/fastly",
		SourceTypeName:        "fastly_compute_acl_entries",
		SourceState:           &tfprotov6.RawState{JSON: legacy},
		TargetTypeName:        c.typeName,
	})
	require.NoError(t, err)
	requireNoErrors(t, moved.Diagnostics)
	refreshed := read(t, server, c, moved.TargetState, moved.TargetPrivate)
	raw, err := refreshed.NewState.Unmarshal(resourceSchema(t, c).Raw.Type())
	require.NoError(t, err)
	var attrs map[string]tftypes.Value
	require.NoError(t, raw.As(&attrs))
	var got map[string]tftypes.Value
	require.NoError(t, attrs["entries"].As(&got))
	require.Len(t, got, len(want))
	for prefix, action := range want {
		var actual string
		value, found := got[prefix]
		require.True(t, found, "missing prefix %s", prefix)
		require.NoError(t, value.As(&actual))
		require.Equal(t, action, actual)
	}
	require.NotContains(t, got, external)
}
