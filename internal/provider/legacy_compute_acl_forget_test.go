package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestLegacyComputeACLForgetUpgrade(t *testing.T) {
	const typ = "fastly_compute_acl_entries"
	server := domainTestServer(t)
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || schemas.ResourceSchemas[typ] == nil || schemas.ResourceSchemas[typ].Version != 1 {
		t.Fatalf("expected a migration-only schema at version 1: %v", err)
	}
	for _, tc := range []struct {
		name, id, parent, managed, entries string
		allow                              bool
	}{
		{"refreshed false or default", "abc/entries", "abc", "false", "{}", true},
		{"managed empty", "abc/entries", "abc", "true", "{}", false},
		{"managed populated", "abc/entries", "abc", "true", `{"192.0.2.0/24":"BLOCK"}`, false},
		{"unrefreshed seed", "abc/entries", "abc", "false", `{"192.0.2.0/24":"ALLOW"}`, false},
		{"null map", "abc/entries", "abc", "false", "null", false},
		{"null mode", "abc/entries", "abc", "null", "{}", false},
		{"wrong parent", "other/entries", "abc", "false", "{}", false},
		{"missing parent", "/entries", "", "false", "{}", false},
		{"invalid parent", "abc/x/entries", "abc/x", "false", "{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"id":%q,"compute_acl_id":%q,"manage_entries":%s,"entries":%s}`, tc.id, tc.parent, tc.managed, tc.entries)
			resp, err := server.UpgradeResourceState(t.Context(), &tfprotov6.UpgradeResourceStateRequest{
				TypeName: typ, Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(raw)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.allow {
				for _, d := range resp.Diagnostics {
					if d.Severity == tfprotov6.DiagnosticSeverityError && strings.Contains(d.Summary, "Cannot forget Compute ACL entries") {
						return
					}
				}
				t.Fatalf("expected ownership rejection: %v", resp.Diagnostics)
			}
			if rpcHasError(resp.Diagnostics) {
				t.Fatal(resp.Diagnostics)
			}
			attrs := targetAttrs(t, server, typ, resp.UpgradedState)
			for field, want := range map[string]string{"id": tc.id, "compute_acl_id": tc.parent} {
				if got, ok := stringAttr(t, attrs, field); !ok || got != want {
					t.Fatalf("%s = %q, want %q", field, got, want)
				}
			}
			var managed bool
			var entries map[string]tftypes.Value
			if attrs["manage_entries"].IsNull() || attrs["manage_entries"].As(&managed) != nil || managed ||
				attrs["entries"].IsNull() || attrs["entries"].As(&entries) != nil || len(entries) != 0 {
				t.Fatal("upgrade changed ownership or entries")
			}
			// A migration-only address must reject normal resource configuration.
			validation, err := server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: typ, Config: &tfprotov6.DynamicValue{JSON: []byte(`{"id":null,"compute_acl_id":"abc","manage_entries":false,"entries":{}}`)},
			})
			if err != nil || !rpcHasError(validation.Diagnostics) {
				t.Fatalf("legacy resource configuration was not rejected: %v", err)
			}
		})
	}
}
