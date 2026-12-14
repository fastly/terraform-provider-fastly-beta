package airuntimecontrolproviderconnection

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type noVersionSuffix struct{}

func (noVersionSuffix) Description(_ context.Context) string {
	return "must not end in /v1"
}

func (v noVersionSuffix) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (noVersionSuffix) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.HasSuffix(req.ConfigValue.ValueString(), "/v1") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid base URL",
			fmt.Sprintf("%s must not end in /v1, which is appended automatically. Got %q.", req.Path, req.ConfigValue.ValueString()))
	}
}

type authField struct {
	path  path.Path
	value types.String
}

// validateAuthFields checks that exactly the fields used by the configured
// auth_type are set. Unknown values are skipped, since they may still resolve
// to either set or unset.
func validateAuthFields(authType string, name types.String, baseURL, region types.String, auth AuthenticationModel) diag.Diagnostics {
	var diags diag.Diagnostics

	authPath := path.Root("authentication")
	fields := map[string]authField{
		"base_url":              {path.Root("base_url"), baseURL},
		"region":                {path.Root("region"), region},
		"api_key":               {authPath.AtName("api_key"), auth.APIKey},
		"customer_role_arn":     {authPath.AtName("customer_role_arn"), auth.CustomerRoleARN},
		"pool_id":               {authPath.AtName("pool_id"), auth.PoolID},
		"workload_provider_id":  {authPath.AtName("workload_provider_id"), auth.WorkloadProviderID},
		"service_account_email": {authPath.AtName("service_account_email"), auth.ServiceAccountEmail},
		"project_id":            {authPath.AtName("project_id"), auth.ProjectID},
		"project_number":        {authPath.AtName("project_number"), auth.ProjectNumber},
	}

	required := requiredFields(authType)
	for _, key := range fieldOrder {
		f := fields[key]
		if f.value.IsUnknown() {
			continue
		}
		_, needed := required[key]
		switch {
		case needed && f.value.IsNull():
			diags.AddAttributeError(f.path, "Missing required argument",
				fmt.Sprintf("%s is required when auth_type is %q.", f.path, authType))
		case !needed && !f.value.IsNull():
			diags.AddAttributeError(f.path, "Unsupported argument",
				fmt.Sprintf("%s is not supported when auth_type is %q.", f.path, authType))
		}
	}

	if want := requiredName(authType); want != "" && !name.IsNull() && !name.IsUnknown() && name.ValueString() != want {
		diags.AddAttributeError(path.Root("name"), "Invalid provider connection name",
			fmt.Sprintf("name must be %q when auth_type is %q. Got %q.", want, authType, name.ValueString()))
	}

	return diags
}

var fieldOrder = []string{
	"base_url",
	"region",
	"api_key",
	"customer_role_arn",
	"pool_id",
	"workload_provider_id",
	"service_account_email",
	"project_id",
	"project_number",
}

func requiredFields(authType string) map[string]struct{} {
	var keys []string
	switch authType {
	case AuthTypeAWSIAM:
		keys = []string{"region", "customer_role_arn"}
	case AuthTypeGCPIAM:
		keys = []string{"region", "pool_id", "workload_provider_id", "service_account_email", "project_id", "project_number"}
	default:
		keys = []string{"base_url", "api_key"}
	}
	out := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		out[k] = struct{}{}
	}
	return out
}

func requiredName(authType string) string {
	switch authType {
	case AuthTypeAWSIAM:
		return NameBedrock
	case AuthTypeGCPIAM:
		return NameVertex
	}
	return ""
}
