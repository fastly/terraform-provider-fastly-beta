package airuntimecontrolvirtualkeyfailoverpolicy

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Every virtual key starts with all failover triggers enabled.
const defaultTriggerEnabled = true

type Model struct {
	ID                    types.String  `tfsdk:"id"`
	KeyID                 types.String  `tfsdk:"key_id"`
	Target                []TargetModel `tfsdk:"target"`
	TimeoutEnabled        types.Bool    `tfsdk:"timeout_enabled"`
	RateLimit429Enabled   types.Bool    `tfsdk:"rate_limit_429_enabled"`
	ServerError5xxEnabled types.Bool    `tfsdk:"server_error_5xx_enabled"`
}

type TargetModel struct {
	ProviderConnectionID types.String `tfsdk:"provider_connection_id"`
}

func ResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the virtual key this failover policy applies to. Same as `key_id`.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"key_id": schema.StringAttribute{
			Required:    true,
			Description: "The ID of the virtual key this failover policy applies to.",
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
			},
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
		},
		"timeout_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(defaultTriggerEnabled),
			Description: "Whether timeouts trigger failover. Default `true`.",
		},
		"rate_limit_429_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(defaultTriggerEnabled),
			Description: "Whether `429` rate-limit responses trigger failover. Default `true`.",
		},
		"server_error_5xx_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(defaultTriggerEnabled),
			Description: "Whether `5xx` server errors trigger failover. Default `true`.",
		},
	}
}

func ResourceBlocks() map[string]schema.Block {
	return map[string]schema.Block{
		"target": schema.ListNestedBlock{
			Description: "The ordered list of provider connections requests are sent to. The first entry is the primary connection; subsequent entries are fallbacks, tried in order. Deleting a provider connection removes it from this list.",
			Validators: []validator.List{
				listvalidator.IsRequired(),
				listvalidator.SizeAtLeast(1),
			},
			NestedObject: schema.NestedBlockObject{
				Attributes: map[string]schema.Attribute{
					"provider_connection_id": schema.StringAttribute{
						Required:    true,
						Description: "The ID of the provider connection.",
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
				},
			},
		},
	}
}
