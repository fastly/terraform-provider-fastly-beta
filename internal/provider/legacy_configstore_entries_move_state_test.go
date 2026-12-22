package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestConfigStoreEntriesMoveState(t *testing.T) {
	server := domainTestServer(t)
	for _, size := range []int{0, 2, 1000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			entries := make(map[string]string, size)
			for i := range size {
				key := fmt.Sprintf("key-%d", i)
				entries[key] = []string{"", "mixed case ✓"}[i%2]
			}
			raw, err := json.Marshal(map[string]any{"id": "abc/entries", "store_id": "abc", "entries": entries, "manage_entries": true})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := moveDomainRPC(server, "fastly_configstore_entries", "fastly_configstore_items", 0, string(raw))
			if err != nil {
				t.Fatal(err)
			}
			if rpcHasError(resp.Diagnostics) || len(resp.TargetPrivate) == 0 || strings.Contains(string(resp.TargetPrivate), "adopt_remote_members") {
				t.Fatalf("expected a guarded move without import adoption: %v", resp.Diagnostics)
			}
			attrs := targetAttrs(t, server, "fastly_configstore_items", resp.TargetState)
			for field, want := range map[string]string{"id": "abc/items", "store_id": "abc"} {
				if got, ok := stringAttr(t, attrs, field); !ok || got != want {
					t.Fatalf("%s = %q, want %q", field, got, want)
				}
			}
			var got map[string]tftypes.Value
			if attrs["items"].IsNull() || attrs["items"].As(&got) != nil || len(got) != len(entries) {
				t.Fatalf("expected %d owned keys", size)
			}
			for key, want := range entries {
				if value, ok := stringAttr(t, got, key); !ok || value != want {
					t.Fatalf("wrong value for %s", key)
				}
			}
		})
	}
}

func TestConfigStoreEntriesMoveStateRejectsUnsafeState(t *testing.T) {
	server := domainTestServer(t)
	for _, tc := range []struct {
		name, owner, entries, id string
		version                  int64
	}{
		{"false", "false", "{}", "abc/entries", 0},
		{"null ownership", "null", "{}", "abc/entries", 0},
		{"missing map", "true", "null", "abc/entries", 0},
		{"null value", "true", `{"key":null}`, "abc/entries", 0},
		{"empty key", "true", `{"":"value"}`, "abc/entries", 0},
		{"unsupported version", "true", "{}", "abc/entries", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"id":%q,"store_id":"abc","manage_entries":%s,"entries":%s}`, tc.id, tc.owner, tc.entries)
			resp, err := moveDomainRPC(server, "fastly_configstore_entries", "fastly_configstore_items", tc.version, raw)
			if err != nil {
				t.Fatal(err)
			}
			if !rpcHasError(resp.Diagnostics) {
				t.Fatal("expected rejected move")
			}
		})
	}
}

func TestConfigStoreInvalidCollectionIDRecovery(t *testing.T) {
	server := domainTestServer(t)
	const raw = `{"id":"other/entries","store_id":"abc","manage_entries":true,"entries":{}}`
	resp, err := moveDomainRPC(server, "fastly_configstore_entries", "fastly_configstore_items", 0, raw)
	if err != nil {
		t.Fatal(err)
	}
	if !rpcHasError(resp.Diagnostics) || len(resp.Diagnostics) != 1 {
		t.Fatalf("expected an invalid identity error, got %v", resp.Diagnostics)
	}
	detail := resp.Diagnostics[0].Detail
	for _, want := range []string{"back up", "terraform state rm", "<store_id>/items", "adopt every existing key"} {
		if !strings.Contains(detail, want) {
			t.Errorf("recovery diagnostic missing %q: %s", want, detail)
		}
	}
	if strings.Contains(detail, "removed") {
		t.Errorf("invalid legacy identity cannot use the removed block: %s", detail)
	}
}

func TestConfigStoreMigrationPublishedSchemas(t *testing.T) {
	dir := os.Getenv("FASTLY_LEGACY_SCHEMA_DIR")
	if dir == "" {
		t.Skip("run the published state schema suite to capture SDKv2 schemas")
	}
	for _, release := range []string{"10.3.0", "10.4.0", "10.5.0", "10.6.0"} {
		for typ, attrs := range map[string]map[string]any{
			"fastly_configstore":         {"id": "string", "name": "string", "force_destroy": "bool"},
			"fastly_configstore_entries": {"id": "string", "store_id": "string", "manage_entries": "bool", "entries": []any{"map", "string"}},
		} {
			got := readPublishedLegacySchema(t, dir, release, typ)
			if got.Version != 0 {
				t.Fatalf("%s %s schema version = %d, want 0", release, typ, got.Version)
			}
			comparePublishedLegacyBlock(t, typ, got.Block, legacyServiceBlock{Attributes: attrs})
		}
	}
}
