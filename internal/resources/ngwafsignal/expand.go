package ngwafsignal

import (
	"context"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/fastly/go-fastly/v19/fastly/ngwaf/v1/signals"
)

// BuildCreateInput always targets every workspace: account signals cannot be
// limited to specific workspaces, so applies_to is not configurable.
func BuildCreateInput(_ context.Context, plan Model) (*signals.CreateInput, diag.Diagnostics) {
	name := service.StringValue(plan.Name)
	description := service.StringValue(plan.Description)

	return &signals.CreateInput{
		Name:        &name,
		Description: &description,
		Scope:       ngwafrule.AccountScope([]string{ngwafrule.AppliesToWildcard}),
	}, nil
}

func BuildUpdateInput(_ context.Context, signalID string, plan Model) (*signals.UpdateInput, diag.Diagnostics) {
	description := service.StringValue(plan.Description)

	return &signals.UpdateInput{
		SignalID:    &signalID,
		Description: &description,
		Scope:       ngwafrule.AccountScopeByID(),
	}, nil
}

// BuildGetInput addresses an account signal by ID alone, which also makes
// bare-ID import work.
func BuildGetInput(signalID string) *signals.GetInput {
	return &signals.GetInput{
		SignalID: &signalID,
		Scope:    ngwafrule.AccountScopeByID(),
	}
}

// BuildDeleteInput addresses an account signal by ID alone, matching
// DELETE /ngwaf/v1/signals/{signal_id}.
func BuildDeleteInput(signalID string) *signals.DeleteInput {
	return &signals.DeleteInput{
		SignalID: &signalID,
		Scope:    ngwafrule.AccountScopeByID(),
	}
}
