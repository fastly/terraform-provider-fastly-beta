package airuntimecontrolproviderconnection

import (
	"context"
	"regexp"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrule"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const (
	AuthTypeAPIKey = "api-key"
	AuthTypeAWSIAM = "aws-iam"
	AuthTypeGCPIAM = "gcp-iam"

	// The aws-iam and gcp-iam auth types each only work with one provider,
	// which the API identifies by the connection name.
	NameBedrock = "bedrock"
	NameVertex  = "vertex"
)

var authTypes = []string{AuthTypeAPIKey, AuthTypeAWSIAM, AuthTypeGCPIAM}

var (
	// The API strips trailing slashes and appends /v1 itself, so either form
	// would never converge with state.
	baseURLPattern = regexp.MustCompile(`^https?://[^/\s]+(/\S*[^/\s])?$`)

	gcpIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{3,31}$`)
)

type Model struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	AuthType       types.String `tfsdk:"auth_type"`
	Models         types.Set    `tfsdk:"models"`
	BaseURL        types.String `tfsdk:"base_url"`
	Region         types.String `tfsdk:"region"`
	Authentication types.Object `tfsdk:"authentication"`
	SecretID       types.String `tfsdk:"secret_id"`
	CreatedAt      types.String `tfsdk:"created_at"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

// AuthenticationModel holds the credential fields. The API never returns any
// of them, so they are carried forward from prior state on every read.
type AuthenticationModel struct {
	APIKey              types.String `tfsdk:"api_key"`
	CustomerRoleARN     types.String `tfsdk:"customer_role_arn"`
	PoolID              types.String `tfsdk:"pool_id"`
	WorkloadProviderID  types.String `tfsdk:"workload_provider_id"`
	ServiceAccountEmail types.String `tfsdk:"service_account_email"`
	ProjectID           types.String `tfsdk:"project_id"`
	ProjectNumber       types.String `tfsdk:"project_number"`
}

var authenticationAttrTypes = map[string]attr.Type{
	"api_key":               types.StringType,
	"customer_role_arn":     types.StringType,
	"pool_id":               types.StringType,
	"workload_provider_id":  types.StringType,
	"service_account_email": types.StringType,
	"project_id":            types.StringType,
	"project_number":        types.StringType,
}

func (m Model) GetAuthentication(ctx context.Context) (AuthenticationModel, diag.Diagnostics) {
	var auth AuthenticationModel
	if m.Authentication.IsNull() || m.Authentication.IsUnknown() {
		return auth, nil
	}
	diags := m.Authentication.As(ctx, &auth, basetypes.ObjectAsOptions{})
	return auth, diags
}

func ResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the provider connection.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The display name of the provider connection. Must be `bedrock` when `auth_type` is `aws-iam`, and `vertex` when `auth_type` is `gcp-iam`. Changing this forces a new provider connection to be created.",
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
			},
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
		},
		"auth_type": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(AuthTypeAPIKey),
			Description: "How AI Runtime Control authenticates with the provider. " + ngwafrule.OneOfDescriptor(authTypes) + " Default `api-key`. `api-key` authenticates with the provider's API key, `aws-iam` assumes an IAM role in your AWS account to call Amazon Bedrock, and `gcp-iam` uses workload identity federation to call Google Vertex AI. Changing this forces a new provider connection to be created.",
			Validators: []validator.String{
				stringvalidator.OneOf(authTypes...),
			},
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
		},
		"models": schema.SetAttribute{
			Required:    true,
			ElementType: types.StringType,
			Description: "The set of AI model identifiers this provider connection is allowed to use, e.g. `[\"gpt-4o\", \"gpt-4o-mini\"]`.",
			Validators: []validator.Set{
				setvalidator.SizeAtLeast(1),
				setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
			},
		},
		"base_url": schema.StringAttribute{
			Optional:    true,
			Description: "The base URL of the provider's API, e.g. `https://api.openai.com`. Required when `auth_type` is `api-key`, and not allowed otherwise. Must be an absolute `http` or `https` URL without a trailing slash or `/v1` suffix, which is appended automatically.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(baseURLPattern, "must be an absolute http or https URL without a trailing slash"),
				noVersionSuffix{},
			},
		},
		"region": schema.StringAttribute{
			Optional:    true,
			Description: "The cloud region API requests are sent to, e.g. `us-east-1` for Amazon Bedrock or `us-central1` for Google Vertex AI. Required when `auth_type` is `aws-iam` or `gcp-iam`, and not allowed otherwise.",
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
			},
		},
		"authentication": schema.SingleNestedAttribute{
			Required:    true,
			Description: "Credentials used to authenticate with the provider. Which fields are required depends on `auth_type`. None of these values are returned by the API, so changes made outside of Terraform are not detected.",
			Attributes: map[string]schema.Attribute{
				"api_key": schema.StringAttribute{
					Optional:    true,
					Sensitive:   true,
					Description: "The provider's secret API key. Required when `auth_type` is `api-key`.",
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
				},
				"customer_role_arn": schema.StringAttribute{
					Optional:    true,
					Description: "The ARN of the IAM role in your AWS account that AI Runtime Control assumes to call Amazon Bedrock. Required when `auth_type` is `aws-iam`. The role's trust policy must reference the role ARN and external ID returned by the [Bedrock setup information](https://www.fastly.com/documentation/reference/api/ai-runtime-control/providers) endpoint.",
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
				},
				"pool_id": schema.StringAttribute{
					Optional:    true,
					Description: "The Google Cloud workload identity pool ID. Required when `auth_type` is `gcp-iam`. Must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter.",
					Validators: []validator.String{
						stringvalidator.RegexMatches(gcpIdentifierPattern, "must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter"),
					},
				},
				"workload_provider_id": schema.StringAttribute{
					Optional:    true,
					Description: "The Google Cloud workload identity provider ID. Required when `auth_type` is `gcp-iam`. Must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter.",
					Validators: []validator.String{
						stringvalidator.RegexMatches(gcpIdentifierPattern, "must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter"),
					},
				},
				"service_account_email": schema.StringAttribute{
					Optional:    true,
					Description: "The email of the Google Cloud service account to impersonate. Required when `auth_type` is `gcp-iam`.",
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
				},
				"project_id": schema.StringAttribute{
					Optional:    true,
					Description: "The Google Cloud project ID. Required when `auth_type` is `gcp-iam`.",
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
				},
				"project_number": schema.StringAttribute{
					Optional:    true,
					Description: "The Google Cloud project number. Required when `auth_type` is `gcp-iam`.",
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
				},
			},
		},
		"secret_id": schema.StringAttribute{
			Computed:    true,
			Description: "An opaque identifier for the secret material backing this provider connection. Not the secret itself. A change in this value indicates the credentials were changed outside of Terraform.",
		},
		"created_at": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when the provider connection was created.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"updated_at": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when the provider connection was last updated.",
		},
	}
}
