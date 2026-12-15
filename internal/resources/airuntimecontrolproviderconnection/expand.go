package airuntimecontrolproviderconnection

import (
	"context"
	"slices"

	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

func BuildCreateInput(ctx context.Context, plan Model) (*providerconnection.CreateInput, diag.Diagnostics) {
	models, diags := expandModels(ctx, plan.Models)
	auth, authDiags := plan.GetAuthentication(ctx)
	diags.Append(authDiags...)
	if diags.HasError() {
		return nil, diags
	}

	return &providerconnection.CreateInput{
		Name:                new(service.StringValue(plan.Name)),
		Models:              models,
		AuthType:            new(service.StringValue(plan.AuthType)),
		BaseURL:             optionalString(plan.BaseURL),
		APIKey:              optionalString(auth.APIKey),
		CustomerRoleARN:     optionalString(auth.CustomerRoleARN),
		Region:              optionalString(plan.Region),
		PoolID:              optionalString(auth.PoolID),
		WorkloadProviderID:  optionalString(auth.WorkloadProviderID),
		ServiceAccountEmail: optionalString(auth.ServiceAccountEmail),
		ProjectID:           optionalString(auth.ProjectID),
		ProjectNumber:       optionalString(auth.ProjectNumber),
	}, diags
}

// BuildUpdateInput only sends what changed, since the API applies a partial
// update. Credentials are compared against prior state because the API never
// returns them.
func BuildUpdateInput(ctx context.Context, id string, plan, state Model) (*providerconnection.UpdateInput, diag.Diagnostics) {
	var diags diag.Diagnostics

	planAuth, d := plan.GetAuthentication(ctx)
	diags.Append(d...)
	stateAuth, d := state.GetAuthentication(ctx)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	input := &providerconnection.UpdateInput{
		ID:                  &id,
		BaseURL:             changedString(plan.BaseURL, state.BaseURL),
		Region:              changedString(plan.Region, state.Region),
		APIKey:              changedString(planAuth.APIKey, stateAuth.APIKey),
		CustomerRoleARN:     changedString(planAuth.CustomerRoleARN, stateAuth.CustomerRoleARN),
		PoolID:              changedString(planAuth.PoolID, stateAuth.PoolID),
		WorkloadProviderID:  changedString(planAuth.WorkloadProviderID, stateAuth.WorkloadProviderID),
		ServiceAccountEmail: changedString(planAuth.ServiceAccountEmail, stateAuth.ServiceAccountEmail),
		ProjectID:           changedString(planAuth.ProjectID, stateAuth.ProjectID),
		ProjectNumber:       changedString(planAuth.ProjectNumber, stateAuth.ProjectNumber),
	}

	if !plan.Models.Equal(state.Models) {
		models, d := expandModels(ctx, plan.Models)
		diags.Append(d...)
		input.Models = models
	}

	return input, diags
}

func BuildGetInput(id string) *providerconnection.GetInput {
	return &providerconnection.GetInput{ID: &id}
}

func BuildDeleteInput(id string) *providerconnection.DeleteInput {
	return &providerconnection.DeleteInput{ID: &id}
}

func expandModels(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	var models []string
	diags := set.ElementsAs(ctx, &models, false)
	slices.Sort(models)
	return models, diags
}

func optionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return new(v.ValueString())
}

func changedString(plan, state types.String) *string {
	if plan.Equal(state) {
		return nil
	}
	return optionalString(plan)
}
