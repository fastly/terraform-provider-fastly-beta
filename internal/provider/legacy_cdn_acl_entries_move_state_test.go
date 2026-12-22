package provider

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCDNACLEntriesMoveState(t *testing.T) {
	server := domainTestServer(t)
	const entry = `{"id":"E1","ip":"192.0.2.0","subnet":"24","negated":true,"comment":"office"}`
	const format = `{"id":"SID/ACL","service_id":"SID","acl_id":"ACL","manage_entries":true,"entry":[%s]}`
	valid := fmt.Sprintf(format, entry)
	v6 := strings.Replace(entry, "192.0.2.0", "2001:db8::", 1)
	v6Alias := strings.NewReplacer("E1", "E2", "2001:db8::", "2001:DB8:0::").Replace(v6)
	for _, tc := range []struct {
		name, raw string
		accepted  bool
	}{
		{"missing managed entries", strings.Replace(valid, "["+entry+"]", "null", 1), false},
		{"managed", valid, true},
		{"empty", fmt.Sprintf(format, ""), true},
		{"IPv4 zero", strings.Replace(valid, `"24"`, `"0"`, 1), true},
		{"IPv6 max", strings.NewReplacer("192.0.2.0", "2001:db8::", "24", "128").Replace(valid), true},
		{"SDK absent subnet", strings.Replace(valid, `"24"`, `""`, 1), true},
		{"source ID mismatch", strings.Replace(valid, "SID/ACL", "SID/other", 1), false},
		{"unmanaged", strings.Replace(valid, "true", "false", 1), false},
		{"unknown ownership", strings.Replace(valid, "true", "null", 1), false},
		{"missing entry id", strings.Replace(valid, `"E1"`, "null", 1), false},
		{"invalid IPv4", strings.Replace(valid, "192.0.2.0", "192.0.2.999", 1), false},
		{"invalid subnet", strings.Replace(valid, "24", "33", 1), false},
		{"ambiguous subnet", strings.Replace(valid, "24", "024", 1), false},
		{"duplicate id", fmt.Sprintf(format, entry+","+strings.Replace(entry, "192.0.2.0", "198.51.100.0", 1)), false},
		{"equivalent IPv6 prefixes", fmt.Sprintf(format, v6+","+v6Alias), false},
		{"distinct IPv6 subnets", fmt.Sprintf(format, v6+","+strings.Replace(v6Alias, `"24"`, `"64"`, 1)), true},
		{"duplicate prefix", fmt.Sprintf(format, entry+","+strings.Replace(entry, "E1", "E2", 1)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := moveDomainRPC(server, "fastly_service_acl_entries", "fastly_service_cdn_acl_entries", 0, tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if rpcHasError(resp.Diagnostics) == tc.accepted {
				t.Fatalf("unexpected move diagnostics: %v", resp.Diagnostics)
			}
			if tc.accepted && (len(resp.TargetPrivate) == 0 || strings.Contains(string(resp.TargetPrivate), "adopt_remote_members")) {
				t.Fatal("expected guarded move independent of import")
			}
		})
	}
}

func TestCDNACLEntriesMigrationPublishedSchemas(t *testing.T) {
	dir := os.Getenv("FASTLY_LEGACY_SCHEMA_DIR")
	if dir == "" {
		t.Skip("run the published state schema suite")
	}
	for _, v := range []string{"10.3.0", "10.4.0", "10.5.0", "10.6.0"} {
		const typ = "fastly_service_acl_entries"
		schema := readPublishedLegacySchema(t, dir, v, typ)
		if schema.Version != 0 {
			t.Fatalf("%s schema version %d", v, schema.Version)
		}
		comparePublishedLegacyBlock(t, typ, schema.Block, legacyServiceBlock{Attributes: map[string]any{"id": "string", "service_id": "string", "acl_id": "string", "manage_entries": "bool"}, BlockTypes: map[string]legacyServiceNested{"entry": {NestingMode: "set", Block: legacyServiceBlock{Attributes: map[string]any{"id": "string", "ip": "string", "subnet": "string", "negated": "bool", "comment": "string"}}}}})
	}
}
