package customdashboard

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, identifies dashboard items by a
// user-set id that is also the API item ID.
const currentSchemaVersion = int64(1)

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_custom_dashboard", "the dashboard ID", upgradeV0Fields)
		}},
	}
}

// upgradeV0Fields accepts both v0 shapes. Items from earlier Framework
// releases already have a key and are left unchanged.
func upgradeV0Fields(fields legacystate.Fields) string {
	if id, _ := fields.String("id"); id == "" {
		return "has no dashboard ID"
	}

	raw, ok := fields["dashboard_item"]
	if !ok || string(raw) == "null" {
		return ""
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var items []map[string]any
	if dec.Decode(&items) != nil {
		return "has dashboard items that can't be read"
	}
	sdkv2 := false
	for _, item := range items {
		if _, framework := item["key"]; framework {
			continue
		}
		sdkv2 = true
		id, _ := item["id"].(string)
		if id == "" {
			return "has a dashboard item without an ID"
		}
		item["key"] = id
		for _, viz := range objects(item["visualization"]) {
			for _, config := range objects(viz["config"]) {
				for _, name := range []string{"calculation_method", "format"} {
					if config[name] == "" {
						config[name] = nil
					}
				}
			}
		}
	}
	// SDKv2 stores an omitted description as "". Only items without a key
	// identify SDKv2 state, so Framework state keeps an explicit "".
	if sdkv2 {
		fields.EmptyToNull("description")
	}
	fields.Set("dashboard_item", items)
	return ""
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
