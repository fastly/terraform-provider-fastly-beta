package airuntimecontrolvirtualkey

import (
	"context"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrule"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var securityActions = []string{"log", "block", "replace"}

type Model struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	ProviderName        types.String `tfsdk:"provider_name"`
	ExpiresAt           types.String `tfsdk:"expires_at"`
	SecurityEnabled     types.Bool   `tfsdk:"security_enabled"`
	SecurityAction      types.String `tfsdk:"security_action"`
	RPMLimit            types.Int64  `tfsdk:"rpm_limit"`
	TPMLimit            types.Int64  `tfsdk:"tpm_limit"`
	SpendLimitEnabled   types.Bool   `tfsdk:"spend_limit_enabled"`
	SpendLimitEnabledOn types.String `tfsdk:"spend_limit_enabled_on"`
	Authentication      types.Object `tfsdk:"authentication"`
	Type                types.String `tfsdk:"type"`
	CreatedAt           types.String `tfsdk:"created_at"`
	CreatedBy           types.String `tfsdk:"created_by"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
	LastUsedAt          types.String `tfsdk:"last_used_at"`
	UserID              types.String `tfsdk:"user_id"`
}

var authenticationAttrTypes = map[string]attr.Type{
	"access_token": types.StringType,
}

func NewAuthenticationObject(accessToken string) types.Object {
	return types.ObjectValueMust(authenticationAttrTypes, map[string]attr.Value{
		"access_token": types.StringValue(accessToken),
	})
}

func ResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the virtual key.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The display name of the virtual key.",
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
			},
		},
		// Terraform reserves the attribute name "provider", so the API's
		// provider field is exposed as provider_name.
		"provider_name": schema.StringAttribute{
			Required:    true,
			Description: "The AI model provider name, e.g. `Anthropic`.",
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
			},
		},
		"expires_at": schema.StringAttribute{
			Optional:    true,
			Description: "The date and time the virtual key expires, in RFC 3339 format. Removing this forces a new virtual key to be created.",
			Validators: []validator.String{
				rfc3339Validator{},
			},
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplaceIf(
					func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.StateValue.IsNull() && req.PlanValue.IsNull()
					},
					"Removing expires_at forces a new virtual key to be created.",
					"Removing `expires_at` forces a new virtual key to be created.",
				),
			},
		},
		"security_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Whether AI Firewall is enabled for requests made with this virtual key.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"security_action": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The action AI Firewall takes when it detects a violation on a request made with this virtual key. Only applies when `security_enabled` is `true`. " + ngwafrule.OneOfDescriptor(securityActions),
			Validators: []validator.String{
				stringvalidator.OneOf(securityActions...),
			},
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"rpm_limit": schema.Int64Attribute{
			Optional:    true,
			Description: "The requests-per-minute rate limit for this virtual key. Omit for no limit.",
			Validators: []validator.Int64{
				int64validator.AtLeast(1),
			},
		},
		"tpm_limit": schema.Int64Attribute{
			Optional:    true,
			Description: "The tokens-per-minute rate limit for this virtual key. Omit for no limit.",
			Validators: []validator.Int64{
				int64validator.AtLeast(1),
			},
		},
		"spend_limit_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(false),
			Description: "Whether a spend limit is enabled for this virtual key. Default `false`.",
		},
		"spend_limit_enabled_on": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when `spend_limit_enabled` was last set to `true`. Not cleared when the spend limit is later disabled.",
		},
		"authentication": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "Credential material for the virtual key.",
			PlanModifiers: []planmodifier.Object{
				objectplanmodifier.UseStateForUnknown(),
			},
			Attributes: map[string]schema.Attribute{
				"access_token": schema.StringAttribute{
					Computed:    true,
					Sensitive:   true,
					Description: "The access token for this virtual key. Only returned when the key is created, and can't be retrieved again afterward.",
				},
			},
		},
		"type": schema.StringAttribute{
			Computed:    true,
			Description: "The type of the resource.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"created_at": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when the virtual key was created.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"created_by": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the user who created the virtual key.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"updated_at": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when the virtual key was last updated.",
		},
		"last_used_at": schema.StringAttribute{
			Computed:    true,
			Description: "Timestamp (UTC) of when the virtual key was last used to make a request.",
		},
		"user_id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the user who created the virtual key.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
	}
}
