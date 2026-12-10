package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestComputeACLEntriesMoveState(t *testing.T) {
	server := domainTestServer(t)
	for _, size := range []int{0, 2, 1000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			entries := make(map[string]string, size)
			for i := range size {
				prefix := fmt.Sprintf("10.0.%d.%d/32", i/256, i%256)
				entries[prefix] = []string{"ALLOW", "BLOCK"}[i%2]
			}
			raw, err := json.Marshal(map[string]any{"id": "abc/entries", "compute_acl_id": "abc", "entries": entries, "manage_entries": true})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := moveDomainRPC(server, "fastly_compute_acl_entries", "fastly_acl_entries", 0, string(raw))
			if err != nil {
				t.Fatal(err)
			}
			if rpcHasError(resp.Diagnostics) || len(resp.TargetPrivate) == 0 || strings.Contains(string(resp.TargetPrivate), "adopt_remote_members") {
				t.Fatalf("expected a guarded move without import adoption: %v", resp.Diagnostics)
			}
			attrs := targetAttrs(t, server, "fastly_acl_entries", resp.TargetState)
			for field, want := range map[string]string{"id": "abc/entries", "acl_id": "abc"} {
				if got, ok := stringAttr(t, attrs, field); !ok || got != want {
					t.Fatalf("%s = %q, want %q", field, got, want)
				}
			}
			var got map[string]tftypes.Value
			if attrs["entries"].IsNull() || attrs["entries"].As(&got) != nil || len(got) != len(entries) {
				t.Fatalf("expected %d owned prefixes", size)
			}
			for prefix, want := range entries {
				if action, ok := stringAttr(t, got, prefix); !ok || action != want {
					t.Fatalf("wrong action for %s", prefix)
				}
			}
		})
	}
}

func TestComputeACLEntriesMoveStateRejectsUnsafeState(t *testing.T) {
	server := domainTestServer(t)
	for _, tc := range []struct {
		name, owner, entries, id string
		version                  int64
	}{
		{"false", "false", "{}", "abc/entries", 0},
		{"null ownership", "null", "{}", "abc/entries", 0},
		{"missing map", "true", "null", "abc/entries", 0},
		{"wrong parent", "true", "{}", "other/entries", 0},
		{"bad action", "true", `{"10.0.0.0/8":"DROP"}`, "abc/entries", 0},
		{"bad prefix", "true", `{"bad":"ALLOW"}`, "abc/entries", 0},
		{"unsupported version", "true", "{}", "abc/entries", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"id":%q,"compute_acl_id":"abc","manage_entries":%s,"entries":%s}`, tc.id, tc.owner, tc.entries)
			resp, err := moveDomainRPC(server, "fastly_compute_acl_entries", "fastly_acl_entries", tc.version, raw)
			if err != nil {
				t.Fatal(err)
			}
			if !rpcHasError(resp.Diagnostics) {
				t.Fatal("expected rejected move")
			}
		})
	}
}

func TestComputeACLEntriesMoveStateOwnershipDiagnostic(t *testing.T) {
	server := domainTestServer(t)
	for name, flag := range map[string]string{
		"false":   `,"manage_entries":false`,
		"omitted": "",
	} {
		t.Run(name, func(t *testing.T) {
			raw := `{"id":"abc/entries","compute_acl_id":"abc","entries":{}` + flag + `}`
			resp, err := moveDomainRPC(server, "fastly_compute_acl_entries", "fastly_acl_entries", 0, raw)
			if err != nil {
				t.Fatal(err)
			}
			if resp.TargetState != nil {
				t.Fatal("rejected ownership returned target state")
			}
			for _, d := range resp.Diagnostics {
				if d.Severity != tfprotov6.DiagnosticSeverityError || d.Summary != "Cannot migrate fastly_compute_acl_entries" {
					continue
				}
				for _, want := range []string{"manage_entries = true", "removed", "destroy = false", "<acl_id>/entries", "adopts all remote prefixes"} {
					if !strings.Contains(d.Detail, want) {
						t.Errorf("missing %q in diagnostic: %s", want, d.Detail)
					}
				}
				return
			}
			t.Fatalf("missing ownership diagnostic: %v", resp.Diagnostics)
		})
	}
}

func TestComputeACLEntriesMoveStatePublishedSchema(t *testing.T) {
	dir := os.Getenv("FASTLY_LEGACY_SCHEMA_DIR")
	if dir == "" {
		t.Skip("run the published state schema suite to capture SDKv2 schemas")
	}
	const name = "fastly_compute_acl_entries"
	got := readPublishedLegacySchema(t, dir, "10.3.0", name)
	if got.Version != 0 {
		t.Fatalf("published schema version = %d, want 0", got.Version)
	}
	comparePublishedLegacyBlock(t, name, got.Block, legacyServiceBlock{Attributes: map[string]any{
		"id": "string", "compute_acl_id": "string", "manage_entries": "bool", "entries": []any{"map", "string"},
	}})
}
