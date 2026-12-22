package compatibility

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The legacy block inventories drive which nested blocks need a rule, so
// they must list exactly the blocks of the published SDKv2 service schemas.
func TestLegacyBlockInventoriesMatchPublishedSchemas(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		pattern   string
		inventory []string
	}{
		{filepath.Join("..", "..", "resources", "servicecdnauto", "testdata", "legacy_service_vcl_schema_v1*_type.json"), legacyVCLBlockInventory},
		{filepath.Join("..", "..", "resources", "servicecomputeauto", "testdata", "legacy_service_compute_schema_v0*_type.json"), legacyComputeBlockInventory},
	} {
		snapshots, err := filepath.Glob(tc.pattern)
		if err != nil || len(snapshots) == 0 {
			t.Fatalf("no published schema snapshots for %s: %v", tc.pattern, err)
		}
		published := make(map[string]struct{})
		for _, snapshot := range snapshots {
			data, err := os.ReadFile(snapshot) // #nosec G304 -- repository-owned fixtures
			if err != nil {
				t.Fatal(err)
			}
			var schema struct {
				Block struct {
					BlockTypes map[string]json.RawMessage `json:"block_types"`
				} `json:"block"`
			}
			if err := json.Unmarshal(data, &schema); err != nil {
				t.Fatalf("%s: %v", snapshot, err)
			}
			for block := range schema.Block.BlockTypes {
				published[block] = struct{}{}
			}
		}
		if got, want := slices.Sorted(slices.Values(tc.inventory)), slices.Sorted(maps.Keys(published)); !slices.Equal(got, want) {
			t.Errorf("inventory for %s differs from published blocks:\n got: %v\nwant: %v", tc.pattern, got, want)
		}
	}
}
