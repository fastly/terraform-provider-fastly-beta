package resourceidentity

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// AIRuntimeControlObjectModel identifies an AI Runtime Control provider
// connection or virtual key by its Fastly-generated ID.
type AIRuntimeControlObjectModel struct {
	ID types.String `tfsdk:"id"`
}

// AIRuntimeControlFailoverPolicyModel identifies the failover policy of an AI
// Runtime Control virtual key. Each key has exactly one policy.
type AIRuntimeControlFailoverPolicyModel struct {
	KeyID types.String `tfsdk:"key_id"`
}

func AIRuntimeControlObjectSchema() identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "Fastly AI Runtime Control object ID.",
			},
		},
	}
}

func AIRuntimeControlFailoverPolicySchema() identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"key_id": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "Fastly AI Runtime Control virtual key ID.",
			},
		},
	}
}

func AIRuntimeControlObject(id types.String) *AIRuntimeControlObjectModel {
	return &AIRuntimeControlObjectModel{ID: id}
}

func AIRuntimeControlFailoverPolicy(keyID types.String) *AIRuntimeControlFailoverPolicyModel {
	return &AIRuntimeControlFailoverPolicyModel{KeyID: keyID}
}

// ImportAIRuntimeControlObject seeds id from an identity-based import so the
// resource's normal Read can populate the remaining state.
func ImportAIRuntimeControlObject(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var identity AIRuntimeControlObjectModel
	importIdentityAttributes(ctx, req, resp, &identity, func() map[string]types.String {
		return map[string]types.String{"id": identity.ID}
	})
}

// ImportAIRuntimeControlFailoverPolicy seeds key_id from an identity-based
// import.
func ImportAIRuntimeControlFailoverPolicy(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var identity AIRuntimeControlFailoverPolicyModel
	importIdentityAttributes(ctx, req, resp, &identity, func() map[string]types.String {
		return map[string]types.String{"key_id": identity.KeyID}
	})
}
