package airuntimecontrolvirtualkeyfailoverpolicy

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

func FlattenToModel(keyID string, policy *key.FailoverPolicy) Model {
	var targets []TargetModel
	for _, t := range policy.Targets {
		targets = append(targets, TargetModel{ProviderConnectionID: types.StringValue(t.ProviderConnectionID)})
	}

	return Model{
		ID:                    types.StringValue(keyID),
		KeyID:                 types.StringValue(keyID),
		Target:                targets,
		TimeoutEnabled:        types.BoolValue(policy.TimeoutEnabled),
		RateLimit429Enabled:   types.BoolValue(policy.RateLimit429Enabled),
		ServerError5xxEnabled: types.BoolValue(policy.ServerError5xxEnabled),
	}
}
