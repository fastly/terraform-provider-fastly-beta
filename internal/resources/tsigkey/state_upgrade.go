package tsigkey

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores secret as a string.
const currentSchemaVersion = int64(1)

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_tsig_key", "the TSIG key ID", upgradeV0Fields)
		}},
	}
}

// upgradeV0Fields accepts both v0 shapes. Earlier Framework releases already
// stored secret as an object.
func upgradeV0Fields(fields legacystate.Fields) string {
	if id, _ := fields.String("id"); id == "" {
		return "has no TSIG key ID"
	}
	if fields.IsObject("secret") {
		return ""
	}
	// SDKv2 stores an omitted description as "", which Read would keep.
	fields.EmptyToNull("description")
	secret, ok := fields.OptionalString("secret")
	if !ok {
		return "has a secret that can't be read"
	}
	if secret != "" {
		fields.Set("secret", map[string]string{"value": secret})
	} else {
		fields.Set("secret", nil)
	}
	return ""
}
