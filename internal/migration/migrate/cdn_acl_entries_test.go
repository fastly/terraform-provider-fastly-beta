package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cdnEntriesFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "cdn_acl_entries", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func seedCDNEntries(t *testing.T, dir, entries string) {
	t.Helper()
	b := trafficFixture(t, "cdn_containers", "legacy.tf")
	writeConfig(t, dir, "main.tf", b)
	writeConfig(t, dir, "entries.tf", entries)
	writeConfig(t, dir, ".terraform.lock.hcl", aclFixture(t, "before/.terraform.lock.hcl"))
}

func TestCDNACLEntriesGolden(t *testing.T) {
	for _, mode := range []string{"managed", "false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			source := cdnEntriesFixture(t, "managed.tf")
			switch mode {
			case "false":
				source = strings.Replace(source, "= true", "= false", 1)
			case "omitted":
				source = strings.Replace(source, "  manage_entries = true\n", "", 1)
			}
			dir := t.TempDir()
			seedCDNEntries(t, dir, source)
			if mode == "managed" {
				// A forgotten collection's identity cannot be referenced.
				writeConfig(t, dir, "outputs.tf", cdnEntriesFixture(t, "outputs.tf"))
			}
			p := newPlan(t, dir)
			if p.Blocked() {
				t.Fatalf("%v %v", p.Issues, p.Analysis.Findings)
			}
			files := changedFiles(p)
			if mode == "managed" {
				if len(p.Moves) != 2 || len(p.Analysis.CollectionForgets) != 0 || files["entries.tf"] != cdnEntriesFixture(t, "expected.tf") ||
					files["migration.tf"] != cdnEntriesFixture(t, "moved.tf") || files["outputs.tf"] != cdnEntriesFixture(t, "outputs_expected.tf") {
					t.Fatalf("unexpected moves %v or managed rewrite: %v", p.Moves, files)
				}
			} else if len(p.Moves) != 1 || len(p.Analysis.CollectionForgets) != 1 || strings.TrimSpace(files["entries.tf"]) != "" ||
				files["migration.tf"] != cdnEntriesFixture(t, "forgotten.tf") {
				t.Fatalf("unexpected forget: %v", files)
			}
			requireStableAfterApply(t, dir, p)
		})
	}
}

func TestCDNACLEntriesUnsafe(t *testing.T) {
	source := cdnEntriesFixture(t, "managed.tf")
	for _, tc := range []struct{ name, old, new string }{
		{"unknown ownership", "manage_entries = true", "manage_entries = var.owner"},
		{"missing ACL", "[\"z_blocked\"]", "[\"other\"]"},
		{"wrong parent", "fastly_service_vcl.demo.acl", "fastly_service_vcl.second.acl"},
		{"positional lookup", "{ for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }[\"z_blocked\"]", "tolist(fastly_service_vcl.demo.acl)[0].acl_id"},
		{"bad IPv4 mask", "\"24\"", "\"33\""},
		{"unknown mask", "\"24\"", "var.mask"},
		{"referenced legacy entry set", source, source + "output \"old_entry_type\" { value = fastly_service_acl_entries.members.entry }"},
		{"referenced forget", source, strings.Replace(source, "manage_entries = true", "manage_entries = false", 1) + "output \"old_id\" { value = fastly_service_acl_entries.members.id }"},
		{"duplicate IP and subnet", source, strings.NewReplacer("2001:db8::", "192.0.2.0", "\"64\"", "\"24\"").Replace(source)},
		{"equivalent IPv6 and subnet", source, strings.NewReplacer("192.0.2.0", "2001:DB8:0::", `"24"`, `"64"`).Replace(source)},
		{"duplicate owner", source, source + strings.Replace(source, "\"members\"", "\"another\"", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			seedCDNEntries(t, dir, strings.Replace(source, tc.old, tc.new, 1))
			requireBlockedACLWrite(t, dir)
		})
	}
}

func TestCDNACLEntriesNameLookup(t *testing.T) {
	for _, mode := range []string{"lookup", "same root input", "other ACL on same service", "subnet sentinels"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			source := cdnEntriesFixture(t, "managed.tf")
			before := trafficFixture(t, "cdn_containers", "legacy.tf")
			lookup := `{ for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }`
			switch mode {
			case "lookup":
				source = strings.Replace(source, lookup+`["z_blocked"]`, "lookup("+lookup+`, "z_blocked", null)`, 1)
			case "same root input":
				before = `variable "acl_name" { type = string }
resource "fastly_service_vcl" "demo" {
  name = "example"
  acl { name = var.acl_name }
}
`
				source = strings.Replace(source, `["z_blocked"]`, "[var.acl_name]", 1)
			case "subnet sentinels":
				source = strings.NewReplacer("\"24\"", "\"0\"", "\"64\"", "\"\"").Replace(source)
			case "other ACL on same service":
				source += strings.NewReplacer("\"members\"", "\"other\"", "z_blocked", "a_trusted", "manage_entries = true", "manage_entries = false").Replace(source)
			}
			seedCDNEntries(t, dir, source)
			writeConfig(t, dir, "main.tf", before)
			p := newPlan(t, dir)
			if p.Blocked() || len(p.Moves) != 2 {
				t.Fatalf("unexpected plan: %v %v", p.Issues, p.Analysis.Findings)
			}
			if mode == "subnet sentinels" {
				got := changedFiles(p)["entries.tf"]
				if !strings.Contains(got, "subnet = 0") || !strings.Contains(got, "subnet = null") {
					t.Fatalf("wrong subnet values: %s", got)
				}
			}
			if mode == "other ACL on same service" && len(p.Analysis.CollectionForgets) != 1 {
				t.Fatal("missing unmanaged collection")
			}
			requireStableAfterApply(t, dir, p)
		})
	}
}
