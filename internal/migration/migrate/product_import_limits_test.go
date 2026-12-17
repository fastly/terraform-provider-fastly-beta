package migrate

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func TestProductImportExpansionBudget(t *testing.T) {
	for _, tc := range []struct {
		name, meta      string
		remaining, want int // A negative want means the expansion must be rejected.
	}{
		{"singleton at limit", "", 1, 1},
		{"singleton over limit", "", 0, -1},
		{"count at limit", fmt.Sprintf("count = %d", maxProductImports), maxProductImports, maxProductImports},
		{"count over remaining", "count = 2", 1, -1},
		{"map over remaining", "for_each = {a=1, b=2}", 1, -1},
		{"set over remaining", "for_each = toset([\"a\", \"b\"])", 1, -1},
		{"set counts distinct keys", "for_each = toset([\"a\", \"a\"])", 1, 1},
		{"zero count with exhausted budget", "count = 0", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte("module \"edge\" {\n" + tc.meta + "\n}\n")
			file, diags := hclsyntax.ParseConfig(src, "main.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			indices, err := moduleIndices(file.Body.(*hclsyntax.Body).Blocks[0], tc.remaining)
			if tc.want < 0 {
				if err == nil || !strings.Contains(err.Error(), "module instance expansions") {
					t.Fatalf("expected expansion limit, got %v", err)
				}
			} else if err != nil || len(indices) != tc.want {
				t.Fatalf("expected %d indices, got %d, err=%v", tc.want, len(indices), err)
			}
		})
	}
}

func TestProductImportZeroCountAncestorBlocksExcessiveExpansion(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "main.tf", "module \"outer\" {\n source = \"./outer\"\n count = 0\n}")
	writeConfig(t, dir, "outer/main.tf", "module \"middle\" {\n source = \"./middle\"\n count = 65\n}")
	writeConfig(t, dir, "outer/middle/main.tf", "module \"leaf\" {\n source = \"./leaf\"\n count = 64\n}")
	writeConfig(t, dir, "outer/middle/leaf/main.tf", `resource "fastly_service_vcl" "shop" {
  product_enablement { domain_inspector = true }
}`)
	before := make(map[string]map[string]string)
	for _, module := range []string{".", "outer", "outer/middle", "outer/middle/leaf"} {
		before[module] = readConfigFiles(t, filepath.Join(dir, module))
	}
	result := newPlan(t, dir)
	if !result.Blocked() || len(result.Changes) != 0 || !slices.ContainsFunc(result.Issues, func(i Issue) bool {
		return strings.Contains(i.Message, "module instance expansions")
	}) {
		t.Fatalf("expected expansion limit before writing, got %v", result.Issues)
	}
	if _, err := result.Apply(t.Context(), privateBackupDir(t)); err == nil {
		t.Fatal("blocked product expansion reported success")
	}
	for module, files := range before {
		if !maps.Equal(files, readConfigFiles(t, filepath.Join(dir, module))) {
			t.Errorf("blocked product expansion changed module %s", module)
		}
	}
}
