package airuntimecontrolvirtualkeys

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/idhash"
)

var _ datasource.DataSource = &DataSource{}

type DataSource struct {
	client *fastly.Client
}

type DataSourceModel struct {
	ID             types.String      `tfsdk:"id"`
	IncludeDeleted types.Bool        `tfsdk:"include_deleted"`
	ProviderName   types.String      `tfsdk:"provider_name"`
	Search         types.String      `tfsdk:"search"`
	VirtualKeys    []VirtualKeyModel `tfsdk:"virtual_keys"`
	Total          types.Int64       `tfsdk:"total"`
}

type VirtualKeyModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Provider            types.String `tfsdk:"provider"`
	Type                types.String `tfsdk:"type"`
	CustomerID          types.String `tfsdk:"customer_id"`
	UserID              types.String `tfsdk:"user_id"`
	UserName            types.String `tfsdk:"user_name"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedAt           types.String `tfsdk:"created_at"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
	ExpiresAt           types.String `tfsdk:"expires_at"`
	DeletedAt           types.String `tfsdk:"deleted_at"`
	LastUsedAt          types.String `tfsdk:"last_used_at"`
	SecurityEnabled     types.Bool   `tfsdk:"security_enabled"`
	SecurityAction      types.String `tfsdk:"security_action"`
	RPMLimit            types.Int64  `tfsdk:"rpm_limit"`
	TPMLimit            types.Int64  `tfsdk:"tpm_limit"`
	SpendLimitEnabled   types.Bool   `tfsdk:"spend_limit_enabled"`
	SpendLimitEnabledOn types.String `tfsdk:"spend_limit_enabled_on"`
}

func NewDataSource() datasource.DataSource {
	return &DataSource{}
}

func (d *DataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ai_runtime_control_virtual_keys"
}

func (d *DataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}

	resp.Schema = schema.Schema{
		Description: "Use this data source to retrieve Fastly AI Runtime Control virtual keys. Access tokens are never returned.",
		Attributes: map[string]schema.Attribute{
			"id": str("Terraform data source identifier."),
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Include deleted virtual keys in the results. Default `false`.",
			},
			"provider_name": schema.StringAttribute{
				Optional:    true,
				Description: "Filter the results by AI model provider name.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"search": schema.StringAttribute{
				Optional:    true,
				Description: "Filter the results to virtual keys whose name contains this substring.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"virtual_keys": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The virtual keys matching the given filters.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          str("The ID of the virtual key."),
						"name":        str("The display name of the virtual key."),
						"provider":    str("The AI model provider name."),
						"type":        str("The type of the resource."),
						"customer_id": str("The ID of the customer account that owns the virtual key."),
						"user_id":     str("The ID of the user who created the virtual key."),
						"user_name":   str("The display name of the user who created the virtual key."),
						"created_by":  str("The display name of the user who created the virtual key."),
						"created_at":  str("Timestamp (UTC) of when the virtual key was created."),
						"updated_at":  str("Timestamp (UTC) of when the virtual key was last updated."),
						"expires_at":  str("The date and time the virtual key expires, in RFC 3339 format. Null if the virtual key doesn't expire."),
						"deleted_at":  str("Timestamp (UTC) of when the virtual key was deleted. Only set when `include_deleted` is `true`."),
						"last_used_at": str(
							"Timestamp (UTC) of when the virtual key was last used to make a request. Null if the virtual key has never been used.",
						),
						"security_enabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether AI Firewall is enabled for requests made with the virtual key.",
						},
						"security_action": str("The action AI Firewall takes when it detects a violation. One of `log`, `block`, or `replace`. Null if it has not been set."),
						"rpm_limit": schema.Int64Attribute{
							Computed:    true,
							Description: "The requests-per-minute rate limit for the virtual key. Null if there is no limit.",
						},
						"tpm_limit": schema.Int64Attribute{
							Computed:    true,
							Description: "The tokens-per-minute rate limit for the virtual key. Null if there is no limit.",
						},
						"spend_limit_enabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether a spend limit is enabled for the virtual key.",
						},
						"spend_limit_enabled_on": str("Timestamp (UTC) of when `spend_limit_enabled` was last set to `true`. Null if it has never been enabled."),
					},
				},
			},
			"total": schema.Int64Attribute{
				Computed:    true,
				Description: "The total number of virtual keys returned.",
			},
		},
	}
}

func (d *DataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	data, diags := fastlyclient.FromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || data == nil {
		return
	}

	d.client = data.Client
}

func (d *DataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state DataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := BuildListInput(state)

	tflog.Debug(ctx, "Reading Fastly AI Runtime Control virtual keys")

	keys, err := key.List(ctx, d.client, input)
	if err != nil {
		resp.Diagnostics.AddError("Error listing AI Runtime Control virtual keys", err.Error())
		return
	}

	state.VirtualKeys, state.ID = Flatten(keys)
	state.Total = types.Int64Value(int64(len(state.VirtualKeys)))

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func BuildListInput(config DataSourceModel) *key.ListInput {
	input := &key.ListInput{}
	if !config.IncludeDeleted.IsNull() && !config.IncludeDeleted.IsUnknown() {
		input.IncludeDeleted = new(config.IncludeDeleted.ValueBool())
	}
	if !config.ProviderName.IsNull() && !config.ProviderName.IsUnknown() {
		input.Provider = new(config.ProviderName.ValueString())
	}
	if !config.Search.IsNull() && !config.Search.IsUnknown() {
		input.Search = new(config.Search.ValueString())
	}
	return input
}

func Flatten(keys []key.VirtualKeyListItem) ([]VirtualKeyModel, types.String) {
	out := make([]VirtualKeyModel, 0, len(keys))
	ids := make([]string, 0, len(keys))
	for _, k := range keys {
		ids = append(ids, k.ID)
		out = append(out, VirtualKeyModel{
			ID:                  types.StringValue(k.ID),
			Name:                types.StringValue(k.Name),
			Provider:            types.StringValue(k.Provider),
			Type:                types.StringValue(k.Type),
			CustomerID:          types.StringValue(k.CustomerID),
			UserID:              types.StringValue(k.UserID),
			UserName:            types.StringValue(k.UserName),
			CreatedBy:           types.StringValue(k.CreatedBy),
			CreatedAt:           types.StringValue(k.CreatedAt),
			UpdatedAt:           types.StringValue(k.UpdatedAt),
			ExpiresAt:           stringPointer(k.ExpiresAt),
			DeletedAt:           stringPointer(k.DeletedAt),
			LastUsedAt:          stringPointer(k.LastUsedAt),
			SecurityEnabled:     types.BoolPointerValue(k.SecurityEnabled),
			SecurityAction:      stringPointer(k.SecurityAction),
			RPMLimit:            intPointer(k.RPMLimit),
			TPMLimit:            intPointer(k.TPMLimit),
			SpendLimitEnabled:   types.BoolValue(k.SpendLimitEnabled),
			SpendLimitEnabledOn: stringPointer(k.SpendLimitEnabledOn),
		})
	}
	return out, types.StringValue(idhash.HashIDs(ids))
}

func stringPointer(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func intPointer(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
