package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const dictionaryType = "fastly_service_dictionary_items"

func dictionaryFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "dictionary_items", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDictionaryItemsGolden(t *testing.T) {
	for _, mode := range []string{"true", "false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			s := dictionaryFixture(t, "managed.tf")
			if mode == "omitted" {
				s = strings.Replace(s, "  manage_items = true\n", "", 1)
			} else {
				s = strings.Replace(s, "= true", "= "+mode, 1)
			}
			seedCDNEntries(t, dir, s)
			p := newPlan(t, dir)
			if p.Blocked() || len(p.Moves) != 1 {
				t.Fatalf("expected only a service move: %v %v", p.Issues, p.Analysis.Findings)
			}
			files := changedFiles(p)
			// Managed items keep their address, so only the service moves.
			if mode == "true" {
				if len(p.Analysis.CollectionForgets) != 0 || files["entries.tf"] != dictionaryFixture(t, "expected.tf") || files["migration.tf"] != dictionaryFixture(t, "moved.tf") {
					t.Fatal("incorrect same-address rewrite")
				}
			} else if len(p.Analysis.CollectionForgets) != 1 || files["migration.tf"] != dictionaryFixture(t, "forgotten.tf") || strings.TrimSpace(files["entries.tf"]) != "" {
				t.Fatal("incorrect forget")
			}
			var out bytes.Buffer
			if err := WriteText(&out, p); err != nil || strings.Contains(out.String(), "fixture-private-value") {
				t.Fatal("invalid preview or value disclosure")
			}
			requireStableAfterApply(t, dir, p)
		})
	}
}

func TestDictionaryItemLiteralConversion(t *testing.T) {
	source := dictionaryFixture(t, "managed.tf")
	const original = `{ bootstrap = "fixture-private-value", blank = "" }`
	for _, tc := range []struct {
		name, literal string
		valid         bool
	}{
		{"mixed primitives", `{ ttl = 300, enabled = false, note = "private-marker" }`, true},
		{"null member", `{ k = null }`, false},
		{"list member", `{ k = ["private-marker"] }`, false},
		{"object member", `{ k = { inner = "private-marker" } }`, false},
		{"overlong string", `{ k = "` + strings.Repeat("a", 8001) + `" }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			seedCDNEntries(t, dir, strings.Replace(source, original, tc.literal, 1))
			p := newPlan(t, dir)
			var out bytes.Buffer
			if err := WriteText(&out, p); err != nil || strings.Contains(out.String(), "private-marker") {
				t.Fatal("unexpected preview error or disclosure")
			}
			if p.Blocked() == tc.valid {
				t.Fatal("unexpected migration decision")
			}
			if tc.valid && !strings.Contains(changedFiles(p)["entries.tf"], tc.literal) {
				t.Fatal("migration changed the configured item expression")
			}
			if !tc.valid && len(p.Changes) != 0 {
				t.Fatal("blocked migration produced file changes")
			}
		})
	}
}

func TestUnsafeDictionaryOwnership(t *testing.T) {
	source := dictionaryFixture(t, "managed.tf")
	for _, tc := range []struct{ name, old, new string }{
		{"unresolved", "manage_items = true", "manage_items = var.owner"},
		{"write-only", `["a_config"]`, `["z_private"]`},
		{"unknown parent", "fastly_service_vcl.demo.dictionary", "fastly_service_vcl.other.dictionary"},
		{"positional", `{ for d in fastly_service_vcl.demo.dictionary : d.name => d.dictionary_id }["a_config"]`, "tolist(fastly_service_vcl.demo.dictionary)[0].dictionary_id"},
		{"duplicate collection", source, source + strings.Replace(source, `"members"`, `"other"`, 1)},
		{"referenced forget", source, strings.Replace(source, "manage_items = true", "manage_items = false", 1) + "output \"ref\" {value = fastly_service_dictionary_items.members.id}\n"},
		{"reference to removed attribute", source, source + "output \"owner\" {value = fastly_service_dictionary_items.members.manage_items}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			seedCDNEntries(t, dir, strings.Replace(source, tc.old, tc.new, 1))
			p := newPlan(t, dir)
			if !p.Blocked() || len(p.Changes) != 0 {
				t.Fatal("unsafe dictionary rewrite was accepted")
			}
		})
	}
}

func TestManagedDictionaryEmptyDefault(t *testing.T) {
	source := dictionaryFixture(t, "managed.tf")
	for _, replacement := range []string{"", "  items = null\n"} {
		dir := t.TempDir()
		seedCDNEntries(t, dir, strings.Replace(source, "  items = { bootstrap = \"fixture-private-value\", blank = \"\" }\n", replacement, 1))
		p := newPlan(t, dir)
		if p.Blocked() || !strings.Contains(changedFiles(p)["entries.tf"], "items = {}") {
			t.Fatalf("missing empty map: %s", changedFiles(p)["entries.tf"])
		}
		requireStableAfterApply(t, dir, p)
	}
}

func TestNativeDictionaryItemsAreNeverForgotten(t *testing.T) {
	const target = `resource "fastly_service_dictionary_items" "existing" {
  service_id = fastly_service_cdn_auto.demo.id
  dictionary_id = fastly_service_cdn_auto.demo.dictionary[0].dictionary_id
  items = { native = "beta" }
}
`
	dir := t.TempDir()
	writeConfig(t, dir, "native.tf", target)
	p := newPlan(t, dir)
	if p.Blocked() || len(p.Changes) != 0 || len(p.Analysis.CollectionForgets) != 0 {
		t.Fatal("native items triggered migration")
	}
	seedCDNEntries(t, dir, dictionaryFixture(t, "managed.tf"))
	if p := newPlan(t, dir); !p.Blocked() || len(p.Changes) != 0 {
		t.Fatal("an opaque native owner on the same target service was ignored")
	}
}

func TestExplicitCDNDictionaryItemsAreNeverForgotten(t *testing.T) {
	const native = `resource "fastly_service_cdn" "demo" { name = "explicit" }

resource "fastly_service_dictionary" "example" {
  service_id = fastly_service_cdn.demo.id
  version    = 1
  name       = "a_config"
}

resource "fastly_service_dictionary_items" "existing" {
  service_id    = fastly_service_cdn.demo.id
  dictionary_id = fastly_service_dictionary.example.dictionary_id
  items         = { native = "beta" }
}
`
	dir := t.TempDir()
	writeConfig(t, dir, "native.tf", native)
	p := newPlan(t, dir)
	if p.Blocked() || len(p.Changes) != 0 || len(p.Analysis.CollectionForgets) != 0 {
		t.Fatalf("explicit CDN dictionary items triggered migration: %v %v %v", p.Issues, p.Analysis.Findings, p.Moves)
	}

	// The legacy and explicit services can share a Terraform label.
	legacy := strings.Replace(dictionaryFixture(t, "managed.tf"), "  manage_items = true\n", "", 1)
	seedCDNEntries(t, dir, legacy)
	p = newPlan(t, dir)
	if p.Blocked() || len(p.Analysis.CollectionForgets) != 1 || len(p.Moves) != 1 {
		t.Fatal("expected only the legacy service move and its dictionary collection forget")
	}
	files := changedFiles(p)
	if _, changed := files["native.tf"]; changed || !strings.Contains(files["migration.tf"], "from = fastly_service_dictionary_items.members") {
		t.Fatal("unexpected changes to the native collection or legacy forget")
	}

	// A legacy ownership switch on an explicit binding still needs investigation.
	writeConfig(t, dir, "native.tf", strings.Replace(native, "  items ", "  manage_items = false\n  items ", 1))
	requireBlockedACLWrite(t, dir)
}
