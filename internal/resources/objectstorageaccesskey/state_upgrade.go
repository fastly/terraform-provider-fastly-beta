package objectstorageaccesskey

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
)

var _ resource.ResourceWithUpgradeState = &Resource{}

// currentSchemaVersion is 1 because version 0 state, written by the legacy
// SDKv2 provider under the same type name, stores secret_key at the top level.
const currentSchemaVersion = int64(1)

func (r *Resource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			legacystate.UpgradeV0JSON(ctx, req, resp, "fastly_object_storage_access_keys", "the access key ID", upgradeV0Fields)
		}},
	}
}

// upgradeV0Fields accepts both v0 shapes. Earlier Framework releases already
// stored the secret in authentication.
func upgradeV0Fields(fields legacystate.Fields) string {
	id, _ := fields.String("id")
	if id == "" {
		return "has no access key ID"
	}
	if fields.IsObject("authentication") {
		return ""
	}

	// The secret is only returned on create, so losing it here is permanent.
	var auth map[string]string
	if secret, ok := fields.String("secret_key"); ok && secret != "" {
		auth = map[string]string{"secret_key": secret}
	}
	fields.Set("authentication", auth)

	if accessKeyID, _ := fields.String("access_key_id"); accessKeyID == "" {
		fields.Set("access_key_id", id)
	}

	// SDKv2 treats an empty list like an omitted one. A stored [] would
	// otherwise plan a replacement, which issues a new secret.
	var buckets []string
	if json.Unmarshal(fields["buckets"], &buckets) == nil && buckets != nil && len(buckets) == 0 {
		fields.Set("buckets", nil)
	}
	return ""
}
