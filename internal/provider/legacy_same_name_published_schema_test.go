package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
)

// publishedSameNameReleases must match the releases exported by
// scripts/test-migration-state-schemas/run.sh.
var publishedSameNameReleases = []string{"9.1.0", "9.5.0", "9.8.0", "10.2.0", "10.3.0", "10.4.0", "10.5.0", "10.6.0"}

// sameNameDedicatedTests have published-schema tests of their own, because
// their upgraders validate ownership values that generated state can't satisfy.
var sameNameDedicatedTests = []string{
	"fastly_configstore",
	"fastly_domain",
	"fastly_domain_service_link",
	"fastly_service_dictionary_items",
}

// sameNameMovedAttributes maps each SDKv2 attribute path that has no
// attribute of the same path in the target schema to the target path its
// state upgrader moves the value to. An empty target means it is dropped.
var sameNameMovedAttributes = map[string]map[string]string{
	"fastly_ai_runtime_control_provider_connection": {
		"api_key":               "authentication.api_key",
		"customer_role_arn":     "authentication.customer_role_arn",
		"pool_id":               "authentication.pool_id",
		"workload_provider_id":  "authentication.workload_provider_id",
		"service_account_email": "authentication.service_account_email",
		"project_id":            "authentication.project_id",
		"project_number":        "authentication.project_number",
	},
	"fastly_ai_runtime_control_virtual_key": {
		"access_token": "authentication.access_token",
		"model":        "", // Removed from the target.
	},
	"fastly_custom_dashboard": {
		"dashboard_item.visualization.type": "", // Always "chart"; removed from the target.
	},
	"fastly_object_storage_access_keys": {
		"secret_key": "authentication.secret_key",
	},
	"fastly_tls_private_key": {
		"key_pem": "private_key.pem",
	},
	"fastly_tls_subscription": {
		"managed_dns_challenge": "", // Deprecated and computed; replaced by managed_dns_challenges.
	},
}

// sameNameNullableAttributes are kept attributes whose generated sample value
// legitimately moves elsewhere: an unrecognized integration config key is
// treated as a secret.
var sameNameNullableAttributes = map[string][]string{
	"fastly_integration": {"config"},
}

type publishedBlock struct {
	Attributes map[string]struct {
		Type json.RawMessage `json:"type"`
	} `json:"attributes"`
	BlockTypes map[string]struct {
		NestingMode string         `json:"nesting_mode"`
		Block       publishedBlock `json:"block"`
	} `json:"block_types"`
}

type publishedResource struct {
	Version int64          `json:"version"`
	Block   publishedBlock `json:"block"`
}

func objectAttrsOf(t *testing.T, attrs map[string]tftypes.Value, name string) map[string]tftypes.Value {
	t.Helper()
	var obj map[string]tftypes.Value
	if err := attrs[name].As(&obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func readPublishedResources(t *testing.T, dir, release string) map[string]publishedResource {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, release+".json")) // #nosec G304 G703 -- explicit test schema directory and fixed release names
	if err != nil {
		t.Fatal(err)
	}
	var schemas struct {
		Providers map[string]struct {
			Resources map[string]publishedResource `json:"resource_schemas"`
		} `json:"provider_schemas"`
	}
	if err := json.Unmarshal(raw, &schemas); err != nil {
		t.Fatal(err)
	}
	return schemas.Providers["registry.terraform.io/fastly/fastly"].Resources
}

func sameNameResourceTypes() []string {
	var types []string
	for _, rule := range compatibility.Default().All() {
		if rule.Kind == compatibility.ConstructResource && rule.Legacy == rule.Target &&
			!slices.Contains(sameNameDedicatedTests, rule.Legacy) && !slices.Contains(types, rule.Legacy) {
			types = append(types, rule.Legacy)
		}
	}
	sort.Strings(types)
	return types
}

func publishedPaths(block publishedBlock, prefix string, out map[string]bool) {
	for name := range block.Attributes {
		out[prefix+name] = true
	}
	for name, nested := range block.BlockTypes {
		out[prefix+name] = true
		publishedPaths(nested.Block, prefix+name+".", out)
	}
}

func targetPaths(block *tfprotov6.SchemaBlock, prefix string, out map[string]bool) {
	for _, attr := range block.Attributes {
		out[prefix+attr.Name] = true
		if attr.NestedType != nil {
			for _, nested := range attr.NestedType.Attributes {
				out[prefix+attr.Name+"."+nested.Name] = true
			}
		}
	}
	for _, nested := range block.BlockTypes {
		out[prefix+nested.TypeName] = true
		targetPaths(nested.Block, prefix+nested.TypeName+".", out)
	}
}

// sampleValue builds a non-null JSON value for a published attribute type, so
// that decoding exercises every attribute's type, not only null values.
func sampleValue(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	var primitive string
	if json.Unmarshal(raw, &primitive) == nil {
		switch primitive {
		case "string":
			return "sample"
		case "number":
			return 1
		case "bool":
			return false
		}
		t.Fatalf("unsupported published type %s", raw)
	}
	var composite []json.RawMessage
	if err := json.Unmarshal(raw, &composite); err != nil || len(composite) != 2 {
		t.Fatalf("unsupported published type %s", raw)
	}
	var kind string
	if err := json.Unmarshal(composite[0], &kind); err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "list", "set":
		return []any{sampleValue(t, composite[1])}
	case "map":
		return map[string]any{"key": sampleValue(t, composite[1])}
	case "object":
		var attrs map[string]json.RawMessage
		if err := json.Unmarshal(composite[1], &attrs); err != nil {
			t.Fatal(err)
		}
		obj := map[string]any{}
		for name, attrType := range attrs {
			obj[name] = sampleValue(t, attrType)
		}
		return obj
	}
	t.Fatalf("unsupported published type %s", raw)
	return nil
}

func sampleState(t *testing.T, block publishedBlock) map[string]any {
	t.Helper()
	state := map[string]any{}
	for name, attr := range block.Attributes {
		state[name] = sampleValue(t, attr.Type)
	}
	for name, nested := range block.BlockTypes {
		obj := sampleState(t, nested.Block)
		if nested.NestingMode == "single" {
			state[name] = obj
		} else {
			state[name] = []any{obj}
		}
	}
	return state
}

// This opt-in test checks every same-name resource against the schemas
// exported from published SDKv2 releases: the source schema version, every
// persisted attribute path, and an upgrade of state built from that schema.
func TestSameNamePublishedSchemas(t *testing.T) {
	t.Parallel()

	dir := os.Getenv("FASTLY_LEGACY_SCHEMA_DIR")
	if dir == "" {
		t.Skip("run scripts/test-migration-state-schemas/run.sh to capture published schemas")
	}
	server := domainTestServer(t)
	targets, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}

	types := sameNameResourceTypes()
	seen := map[string]bool{}
	for _, release := range publishedSameNameReleases {
		published := readPublishedResources(t, dir, release)
		for _, typeName := range types {
			legacy, found := published[typeName]
			if !found {
				continue
			}
			seen[typeName] = true
			t.Run(release+"/"+typeName, func(t *testing.T) {
				if legacy.Version != 0 {
					t.Fatalf("published schema version = %d, want 0", legacy.Version)
				}

				legacyPaths, wantPaths := map[string]bool{}, map[string]bool{}
				publishedPaths(legacy.Block, "", legacyPaths)
				targetPaths(targets.ResourceSchemas[typeName].Block, "", wantPaths)
				for path := range legacyPaths {
					if _, moved := sameNameMovedAttributes[typeName][path]; !wantPaths[path] && !moved {
						t.Errorf("published attribute %s has no target attribute and is not handled by the state upgrade", path)
					}
				}

				state := sampleState(t, legacy.Block)
				state["id"] = "sample-id"
				raw, err := json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := server.UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{
					TypeName: typeName, Version: 0, RawState: &tfprotov6.RawState{JSON: raw},
				})
				if err != nil || rpcHasError(resp.Diagnostics) {
					t.Fatalf("UpgradeResourceState: %v %v", err, resp.Diagnostics)
				}

				// Every value must survive, at its old path or where it moved.
				upgraded := targetAttrs(t, server, typeName, resp.UpgradedState)
				for name := range legacy.Block.Attributes {
					if wantPaths[name] && upgraded[name].IsNull() && !slices.Contains(sameNameNullableAttributes[typeName], name) {
						t.Errorf("%s is null after the upgrade", name)
					}
				}
				for from, to := range sameNameMovedAttributes[typeName] {
					if !legacyPaths[from] || to == "" {
						continue
					}
					parent, child, _ := strings.Cut(to, ".")
					if upgraded[parent].IsNull() || objectAttrsOf(t, upgraded, parent)[child].IsNull() {
						t.Errorf("%s did not move to %s", from, to)
					}
				}
			})
		}
	}
	for _, typeName := range types {
		if !seen[typeName] {
			t.Errorf("%s is not in any published release", typeName)
		}
	}
}
