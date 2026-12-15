package airuntimecontrolvirtualkey

import (
	"time"

	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/hashicorp/terraform-plugin-framework/types"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

// BuildCreateInput omits spend_limit_enabled, which the API only accepts on
// update.
func BuildCreateInput(plan Model) (*key.CreateInput, error) {
	expiresAt, err := parseExpiresAt(plan.ExpiresAt)
	if err != nil {
		return nil, err
	}

	input := &key.CreateInput{
		Name:           new(service.StringValue(plan.Name)),
		Provider:       new(service.StringValue(plan.ProviderName)),
		ExpiresAt:      expiresAt,
		SecurityAction: knownString(plan.SecurityAction),
	}
	if known(plan.SecurityEnabled) {
		input.SecurityEnabled = new(plan.SecurityEnabled.ValueBool())
	}
	if known(plan.RPMLimit) {
		input.RPMLimit = new(int(plan.RPMLimit.ValueInt64()))
	}
	if known(plan.TPMLimit) {
		input.TPMLimit = new(int(plan.TPMLimit.ValueInt64()))
	}
	return input, nil
}

// BuildUpdateInput only sends what changed, since the API applies a partial
// update.
func BuildUpdateInput(id string, plan, state Model) (*key.UpdateInput, error) {
	input := &key.UpdateInput{KeyID: &id}

	if !plan.Name.Equal(state.Name) {
		input.Name = knownString(plan.Name)
	}
	if !plan.ProviderName.Equal(state.ProviderName) {
		input.Provider = knownString(plan.ProviderName)
	}
	if !plan.ExpiresAt.Equal(state.ExpiresAt) && !sameInstant(plan.ExpiresAt.ValueString(), state.ExpiresAt.ValueString()) {
		expiresAt, err := parseExpiresAt(plan.ExpiresAt)
		if err != nil {
			return nil, err
		}
		input.ExpiresAt = expiresAt
	}
	if known(plan.SecurityEnabled) && !plan.SecurityEnabled.Equal(state.SecurityEnabled) {
		input.SecurityEnabled = new(plan.SecurityEnabled.ValueBool())
	}
	if !plan.SecurityAction.Equal(state.SecurityAction) {
		input.SecurityAction = knownString(plan.SecurityAction)
	}
	if !plan.RPMLimit.Equal(state.RPMLimit) {
		input.RPMLimit = nullableLimit(plan.RPMLimit)
	}
	if !plan.TPMLimit.Equal(state.TPMLimit) {
		input.TPMLimit = nullableLimit(plan.TPMLimit)
	}
	if known(plan.SpendLimitEnabled) && !plan.SpendLimitEnabled.Equal(state.SpendLimitEnabled) {
		input.SpendLimitEnabled = new(plan.SpendLimitEnabled.ValueBool())
	}

	return input, nil
}

func BuildEnableSpendLimitInput(id string) *key.UpdateInput {
	return &key.UpdateInput{KeyID: &id, SpendLimitEnabled: new(true)}
}

func BuildGetInput(id string) *key.GetInput {
	return &key.GetInput{KeyID: &id}
}

func BuildDeleteInput(id string) *key.DeleteInput {
	return &key.DeleteInput{KeyID: &id}
}

// parseExpiresAt converts to UTC, which is what the API stores, so an
// offset-based value in configuration is never sent as-is.
func parseExpiresAt(v types.String) (*time.Time, error) {
	if !known(v) {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v.ValueString())
	if err != nil {
		return nil, err
	}
	t = t.UTC()
	return &t, nil
}

// nullableLimit maps a removed rate limit to an explicit null, which the API
// treats as "no limit".
func nullableLimit(v types.Int64) *fastly.Nullable[int] {
	if v.IsNull() {
		return fastly.NullValue[int]()
	}
	if v.IsUnknown() {
		return nil
	}
	return fastly.NewNullable(int(v.ValueInt64()))
}

type maybeUnknown interface {
	IsNull() bool
	IsUnknown() bool
}

func known(v maybeUnknown) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func knownString(v types.String) *string {
	if !known(v) {
		return nil
	}
	return new(v.ValueString())
}
