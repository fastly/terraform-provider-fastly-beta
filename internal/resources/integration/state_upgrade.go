package integration

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	gofastly "github.com/fastly/go-fastly/v19/fastly"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores secrets in config.
const currentSchemaVersion = int64(1)

// nonSecretConfigKeys lists, per type, the config keys that belong in the
// non-sensitive config map. Every other legacy key moves to authentication,
// so an unrecognized key is never exposed in plan output.
var nonSecretConfigKeys = map[string][]string{
	gofastly.IntegrationTypeDatadog:   {"site"},
	gofastly.IntegrationTypeJiraIssue: {"baseurl", "username", "projectkey", "issuetype"},
	typeMailingList:                   {"address"},
	typeNewRelic:                      {"account"},
}

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_integration", "the integration ID", upgradeV0Fields)
		}},
	}
}

// upgradeV0Fields accepts both v0 shapes. Only earlier Framework releases
// stored an authentication attribute.
func upgradeV0Fields(fields legacystate.Fields) string {
	if id, _ := fields.String("id"); id == "" {
		return "has no integration ID"
	}
	if _, framework := fields["authentication"]; framework {
		return ""
	}
	fields.EmptyToNull("description")

	var legacy map[string]string
	if json.Unmarshal(fields["config"], &legacy) != nil {
		return "has a config map that can't be read"
	}
	if legacy == nil {
		return ""
	}

	integrationType, _ := fields.String("type")
	config, authentication := map[string]string{}, map[string]string{}
	for k, v := range legacy {
		authentication[k] = v
	}
	for _, k := range nonSecretConfigKeys[integrationType] {
		if v, ok := legacy[k]; ok {
			config[k] = v
			delete(authentication, k)
		}
	}

	fields.Set("config", nilIfEmpty(config))
	fields.Set("authentication", nilIfEmpty(authentication))
	return ""
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}
