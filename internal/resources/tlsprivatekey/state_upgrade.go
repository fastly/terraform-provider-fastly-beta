package tlsprivatekey

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores key_pem at the top level.
const currentSchemaVersion = int64(1)

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_tls_private_key", "the private key ID", upgradeV0Fields)
		}},
	}
}

// upgradeV0Fields accepts both v0 shapes. Earlier Framework releases already
// stored the PEM in private_key. private_key forces replacement, so dropping
// key_pem would plan to replace a key that certificates may depend on.
func upgradeV0Fields(fields legacystate.Fields) string {
	if id, _ := fields.String("id"); id == "" {
		return "has no private key ID"
	}
	if fields.IsObject("private_key") {
		return ""
	}
	pem, ok := fields.OptionalString("key_pem")
	if !ok {
		return "has a key_pem that can't be read"
	}
	if pem != "" {
		fields.Set("private_key", map[string]string{"pem": pem})
	} else {
		fields.Set("private_key", nil)
	}
	return ""
}
