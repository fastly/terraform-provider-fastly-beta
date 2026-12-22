package provider

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestDictionaryItemsUpgrade(t *testing.T) {
	const typ = "fastly_service_dictionary_items"
	server := domainTestServer(t)
	for _, tc := range []struct {
		name, mode, items, id string
		valid                 bool
	}{
		{"managed", "true", `{"k":"private-value","blank":""}`, "svc/dict", true},
		{"managed empty", "true", "{}", "svc/dict", true},
		{"unmanaged", "false", "{}", "svc/dict", true},
		{"unmanaged null items", "false", "null", "svc/dict", true},
		{"unmanaged omitted items", "false", "", "svc/dict", true},
		{"unmanaged null items invalid ID", "false", "null", "other/dict", false},
		{"managed omitted items", "true", "", "svc/dict", false},
		{"native v0", "", "{\"k\":\"native\"}", "svc/dict", true},
		{"unknown ownership", "null", "{}", "svc/dict", false},
		{"unrefreshed unmanaged", "false", `{"k":"seed"}`, "svc/dict", false},
		{"bad identity", "true", "{}", "other/dict", false},
		{"missing map", "true", "null", "svc/dict", false},
		{"null member", "true", `{"k":null}`, "svc/dict", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := map[string]any{"id": tc.id, "service_id": "svc", "dictionary_id": "dict"}
			if tc.items != "" {
				raw["items"] = json.RawMessage(tc.items)
			}
			if tc.mode != "" {
				raw["manage_items"] = json.RawMessage(tc.mode)
			}
			b, err := json.Marshal(raw)
			require.NoError(t, err)
			resp, err := server.UpgradeResourceState(t.Context(), &tfprotov6.UpgradeResourceStateRequest{TypeName: typ, Version: 0, RawState: &tfprotov6.RawState{JSON: b}})
			require.NoError(t, err)
			if !tc.valid {
				require.True(t, rpcHasError(resp.Diagnostics))
				return
			}
			require.False(t, rpcHasError(resp.Diagnostics))
			attrs := targetAttrs(t, server, typ, resp.UpgradedState)
			for k, w := range map[string]string{"id": "svc/dict", "service_id": "svc", "dictionary_id": "dict"} {
				v, ok := stringAttr(t, attrs, k)
				require.True(t, ok)
				require.Equal(t, w, v)
			}
			var want map[string]string
			if tc.items != "" {
				require.NoError(t, json.Unmarshal([]byte(tc.items), &want))
			}
			require.False(t, attrs["items"].IsNull())
			var got map[string]tftypes.Value
			require.NoError(t, attrs["items"].As(&got))
			require.Len(t, got, len(want))
			for k, v := range want {
				s, ok := stringAttr(t, got, k)
				require.True(t, ok)
				require.Equal(t, v, s)
			}
			if tc.mode == "" {
				require.True(t, attrs["legacy_manage_items"].IsNull())
				return
			}
			var mode bool
			require.NoError(t, attrs["legacy_manage_items"].As(&mode))
			require.Equal(t, tc.mode == "true", mode)
		})
	}
}

func TestDictionaryItemsMigrationPublishedSchemas(t *testing.T) {
	dir := os.Getenv("FASTLY_LEGACY_SCHEMA_DIR")
	if dir == "" {
		t.Skip("run the published SDKv2 schema suite")
	}
	for _, v := range []string{"10.3.0", "10.4.0", "10.5.0", "10.6.0"} {
		const typ = "fastly_service_dictionary_items"
		s := readPublishedLegacySchema(t, dir, v, typ)
		require.EqualValues(t, 0, s.Version)
		comparePublishedLegacyBlock(t, typ, s.Block, legacyServiceBlock{Attributes: map[string]any{"id": "string", "service_id": "string", "dictionary_id": "string", "manage_items": "bool", "items": []any{"map", "string"}}})
	}
}
