package servicecompute

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 so that version 0 state written by the legacy
// SDKv2 provider under the same type name is checked before it is read.
const currentSchemaVersion = int64(1)

// sdkv2OnlyAttributes are always stored by the SDKv2 resource and never by
// earlier Framework releases.
var sdkv2OnlyAttributes = []string{"active_version", "cloned_version", "activate"}

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: upgradeV0},
	}
}

// upgradeV0 rejects SDKv2 state. That resource managed the whole service
// configuration, and this one manages only the service, so reading it here
// would silently stop managing every backend, domain, and package.
func upgradeV0(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	var fields map[string]json.RawMessage
	if req.RawState != nil && json.Unmarshal(req.RawState.JSON, &fields) == nil {
		for _, name := range sdkv2OnlyAttributes {
			if _, ok := fields[name]; ok {
				resp.Diagnostics.AddError(
					"Cannot upgrade fastly_service_compute state",
					"This `fastly_service_compute` state was written by the SDKv2 provider, which managed the service's full configuration. "+
						"To keep managing that configuration, migrate the resource to `fastly_service_compute_auto` with a `moved` block. "+
						"To manage only the service with this resource, remove it from state with a `removed` block (`lifecycle { destroy = false }`) "+
						"or `terraform state rm`, then import it with the service ID.",
				)
				return
			}
		}
	}
	legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_service_compute", "the service ID", func(legacystate.Fields) string { return "" })
}
