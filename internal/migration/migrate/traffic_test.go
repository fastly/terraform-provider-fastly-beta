package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func trafficFixture(t *testing.T, name, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "traffic", name, file)) // #nosec G304 -- repository-owned fixtures
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPlanTrafficBlocksGolden(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"published_header_gzip", "published_director", "multi_block", "cdn_containers", "compute_blocks", "cdn_settings"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := trafficFixture(t, name, "legacy.tf")
			want := trafficFixture(t, name, "expected.tf")
			requireTargetSchemaShape(t, want)
			writeConfig(t, dir, "main.tf", source)
			result := newPlan(t, dir)
			if result.Blocked() || len(result.Moves) == 0 {
				t.Fatalf("traffic plan blocked: %v %v", result.Issues, result.Analysis.Findings)
			}
			if got := changedFile(t, result, "main.tf"); got != want {
				t.Fatalf("traffic golden mismatch:\n%s", got)
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}

func TestPlanTrafficBlocksRejectsUnsupportedValues(t *testing.T) {
	t.Parallel()
	for i, tc := range []struct{ blocks, want string }{
		{"director {\n    name = \"d\"\n    backends = [\"a\"]\n    type = 2\n  }", `director "type"`},
		{"director {\n    name = \"d\"\n    backends = [\"a\"]\n    type = 5\n  }", `director "type"`},
		{"director {\n    name = \"d\"\n    backends = [\"a\"]\n    type = \"hash\"\n  }", `director "type"`},
		{"director {\n    name = \"d\"\n    backends = [\"a\"]\n    type = -1\n  }", `director "type"`},
		{"cache_setting {\n    name = \"c\"\n    action = \"lookup\"\n  }", `cache_setting "action"`},
		{"request_setting {\n    name = \"r\"\n    xff = \"sometimes\"\n  }", `request_setting "xff"`},
		{"request_setting {\n    name = \"r\"\n    action = \"${\"PASS\"}\"\n  }", `request_setting "action"`},
		{"condition {\n    name = var.name\n    statement = \"true\"\n    type = \"REQUEST\"\n  }\n  condition {\n    name = \"b\"\n    statement = \"true\"\n    type = \"REQUEST\"\n  }", "needs a quoted name"},
		{"header {\n    name = \"h\"\n    type = \"request\"\n    action = \"set\"\n    destination = \"http.X\"\n  }\n  header {\n    name = \"h\"\n    type = \"request\"\n    action = \"set\"\n    destination = \"http.Y\"\n  }", "duplicate names"},
	} {
		dir := t.TempDir()
		writeConfig(t, dir, "main.tf", "resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n  "+tc.blocks+"\n}\n")
		result := newPlan(t, dir)
		if !result.Blocked() || len(result.Changes) != 0 {
			t.Fatalf("case %d: unsupported value was not blocked", i)
		}
		found := false
		for _, finding := range result.Analysis.Findings {
			found = found || strings.Contains(finding.Message, tc.want)
		}
		if !found {
			t.Fatalf("case %d: missing finding %q in %v", i, tc.want, result.Analysis.Findings)
		}
	}
}

func TestPlanTrafficBlocksExpressions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := `resource "fastly_service_vcl" "demo" {
  name = "demo"
  director {
    name     = "d"
    backends = ["a"]
    type     = var.director_type
  }
  cache_setting {
    name   = "c"
    action = var.action
  }
}
`
	writeConfig(t, dir, "main.tf", source)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("expression values blocked: %v %v", result.Issues, result.Analysis.Findings)
	}
	got := changedFile(t, result, "main.tf")
	for _, keep := range []string{
		"type     = var.director_type",
		"action = var.action == null || var.action == \"\" ? null : lower(var.action)",
	} {
		if !strings.Contains(got, keep) {
			t.Fatalf("expression %q missing:\n%s", keep, got)
		}
	}
}

func TestPlanCDNContainersRejectsAmbiguity(t *testing.T) {
	t.Parallel()
	source := trafficFixture(t, "cdn_containers", "legacy.tf")
	for name, hcl := range map[string]string{
		"duplicate ACL":           strings.Replace(source, `"z_blocked"`, `"a_trusted"`, 1),
		"unknown dictionary name": strings.Replace(source, `"z_private"`, "var.service_name", 1),
		"positional ACL":          source + `output "unsafe" { value = tolist(fastly_service_vcl.demo.acl)[0].acl_id }`,
		"positional dictionary":   source + `output "unsafe" { value = fastly_service_vcl.demo.dictionary[0].dictionary_id }`,
		"ordered projection":      source + `output "unsafe" { value = [for d in fastly_service_vcl.demo.dictionary : d.dictionary_id] }`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", hcl)
			result := newPlan(t, dir)
			if !result.Blocked() || len(result.Changes) != 0 {
				t.Fatalf("expected blocked migration, got %v", result.Analysis.Findings)
			}
			if _, err := result.Apply(t.Context(), privateBackupDir(t)); err == nil {
				t.Fatal("unsafe migration was applied")
			}
			if got := readConfigFiles(t, dir); len(got) != 1 || got["main.tf"] != hcl {
				t.Fatal("blocked migration changed the project")
			}
		})
	}
}

func TestPlanCDNContainersBlocksUnsupportedMemberOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, flag, id, members, rule string }{
		{"fastly_service_acl_entries", "manage_entries", "acl_id", "{ for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }", "resource-service-acl-entries"},
		{"fastly_service_dictionary_items", "manage_items", "dictionary_id", "{ for d in fastly_service_vcl.demo.dictionary : d.name => d.dictionary_id }", "resource-service-dictionary-items"},
	} {
		for _, mode := range []string{"true", "false", "omitted"} {
			t.Run(tc.kind+"/"+mode, func(t *testing.T) {
				dir := t.TempDir()
				writeConfig(t, dir, "service.tf", trafficFixture(t, "cdn_containers", "legacy.tf"))
				setting := ""
				if mode != "omitted" {
					setting = tc.flag + " = " + mode
				}
				writeConfig(t, dir, "members.tf", fmt.Sprintf(`resource %q "members" {
  for_each   = %s
  service_id = fastly_service_vcl.demo.id
  %s = each.value
  %s
}
`, tc.kind, tc.members, tc.id, setting))
				result := newPlan(t, dir)
				if !result.Blocked() || len(result.Changes) != 0 || len(result.Moves) != 0 {
					t.Fatal("unsupported dependent ownership allowed a partial service migration")
				}
				for _, finding := range result.Analysis.Findings {
					if finding.RuleID == tc.rule {
						return
					}
				}
				t.Fatalf("missing ownership blocker for %s: %v", tc.kind, result.Analysis.Findings)
			})
		}
	}
}
