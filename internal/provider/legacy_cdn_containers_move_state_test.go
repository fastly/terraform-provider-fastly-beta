package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Exercise the protocol boundary, including SDKv2 set decoding, target list
// ordering and the one-time refresh check. The two namespaces are independent.
func TestLegacyServiceMoveStateCDNContainers(t *testing.T) {
	t.Parallel()
	tc := legacyMoveCases[0]
	for _, release := range []string{"9.1.0", "10.3.0"} {
		t.Run(release, func(t *testing.T) {
			fixture := historicalLegacyMoveFixture(t, tc, release)
			state := legacyMoveStateValue(fixture, false)
			state["acl"] = []any{
				map[string]any{"name": "zulu", "acl_id": "A2", "force_destroy": true},
				map[string]any{"name": "alpha", "acl_id": "A1", "force_destroy": nil},
			}
			state["dictionary"] = []any{
				map[string]any{"name": "zulu", "dictionary_id": "D2", "force_destroy": false, "write_only": true},
				map[string]any{"name": "alpha", "dictionary_id": "D1", "force_destroy": true},
			}
			raw, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			resp, server := invokeLegacyMoveRPC(t, tc, fixture.Version, raw)
			if legacyMoveError(resp) || resp.TargetState == nil {
				t.Fatalf("move failed: %v", resp.Diagnostics)
			}
			schema, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			moved, err := resp.TargetState.Unmarshal(schema.ResourceSchemas[tc.target].ValueType())
			if err != nil {
				t.Fatal(err)
			}
			var attrs map[string]tftypes.Value
			if err := moved.As(&attrs); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"acl", "dictionary"} {
				var blocks []tftypes.Value
				if err := attrs[kind].As(&blocks); err != nil || len(blocks) != 2 {
					t.Fatalf("expected two moved %s blocks, got %d: %v", kind, len(blocks), err)
				}
				for i, block := range blocks {
					var fields map[string]tftypes.Value
					if err := block.As(&fields); err != nil {
						t.Fatal(err)
					}
					want := state[kind].([]any)[1-i].(map[string]any)
					for name, field := range fields {
						value := want[name]
						if value == nil && (name == "force_destroy" || name == "write_only") {
							value = false
						}
						if !field.Equal(tftypes.NewValue(field.Type(), value)) {
							t.Errorf("%s[%d].%s = %s, want %v", kind, i, name, field, value)
						}
					}
				}
			}
			if !strings.Contains(string(resp.TargetPrivate), "verify_moved_cdn_containers") {
				t.Fatal("missing first-refresh container check")
			}
		})
	}
}

func TestLegacyServiceMoveStateRejectsAmbiguousCDNContainers(t *testing.T) {
	t.Parallel()
	tc := legacyMoveCases[0]
	fixture := readLegacyMoveFixture(t, tc, tc.fixtureCurrent)
	for _, kind := range []string{"acl", "dictionary"} {
		for _, test := range []struct{ label, name, id string }{
			{"duplicate name", "one", "second"},
			{"duplicate ID", "two", "first"},
			{"missing name", "", "second"},
			{"missing ID", "two", ""},
		} {
			t.Run(kind+"/"+test.label, func(t *testing.T) {
				state := legacyMoveStateValue(fixture, false)
				state[kind] = []any{
					map[string]any{"name": "one", kind + "_id": "first", "force_destroy": true},
					map[string]any{"name": test.name, kind + "_id": test.id, "force_destroy": false},
				}
				raw, err := json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
				resp, _ := invokeLegacyMoveRPC(t, tc, fixture.Version, raw)
				if !legacyMoveError(resp) {
					t.Fatal("ambiguous legacy container state was accepted")
				}
			})
		}
	}
}
