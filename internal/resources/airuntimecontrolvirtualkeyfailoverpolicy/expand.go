package airuntimecontrolvirtualkeyfailoverpolicy

import (
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

// BuildPutInput sends the whole policy, since the API replaces it on every
// PUT.
func BuildPutInput(keyID string, plan Model) *key.UpdateFailoverPolicyInput {
	targets := make([]key.FailoverTarget, 0, len(plan.Target))
	for _, t := range plan.Target {
		targets = append(targets, key.FailoverTarget{ProviderConnectionID: service.StringValue(t.ProviderConnectionID)})
	}

	return &key.UpdateFailoverPolicyInput{
		KeyID:                 &keyID,
		Targets:               targets,
		TimeoutEnabled:        new(service.BoolValue(plan.TimeoutEnabled)),
		RateLimit429Enabled:   new(service.BoolValue(plan.RateLimit429Enabled)),
		ServerError5xxEnabled: new(service.BoolValue(plan.ServerError5xxEnabled)),
	}
}

// BuildResetInput restores the policy every key starts with. There is no
// DELETE endpoint, and omitting targets clears them.
func BuildResetInput(keyID string) *key.UpdateFailoverPolicyInput {
	return &key.UpdateFailoverPolicyInput{
		KeyID:                 &keyID,
		TimeoutEnabled:        new(defaultTriggerEnabled),
		RateLimit429Enabled:   new(defaultTriggerEnabled),
		ServerError5xxEnabled: new(defaultTriggerEnabled),
	}
}

func BuildGetInput(keyID string) *key.GetFailoverPolicyInput {
	return &key.GetFailoverPolicyInput{KeyID: &keyID}
}
