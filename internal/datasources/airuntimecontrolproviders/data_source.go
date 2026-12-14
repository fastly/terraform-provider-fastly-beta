package airuntimecontrolproviders

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	aiprovider "github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/provider"
	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/idhash"
)

var _ datasource.DataSource = &DataSource{}

type DataSource struct {
	client *fastly.Client
}

type DataSourceModel struct {
	ID        types.String    `tfsdk:"id"`
	Providers []ProviderModel `tfsdk:"providers"`
	Total     types.Int64     `tfsdk:"total"`
}

type ProviderModel struct {
	ID             types.String `tfsdk:"id"`
	DisplayName    types.String `tfsdk:"display_name"`
	DefaultBaseURL types.String `tfsdk:"default_base_url"`
	Models         []ModelModel `tfsdk:"models"`
}

type ModelModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	ProviderID  types.String `tfsdk:"provider_id"`
}

func NewDataSource() datasource.DataSource {
	return &DataSource{}
}

func (d *DataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ai_runtime_control_providers"
}

func (d *DataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to retrieve the AI providers supported by Fastly AI Runtime Control, with each provider's available models.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Terraform data source identifier.",
			},
			"providers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The AI providers supported by AI Runtime Control, with each provider's available models nested within.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The provider identifier, e.g. `anthropic`.",
						},
						"display_name": schema.StringAttribute{
							Computed:    true,
							Description: "The human-readable name of the provider, e.g. `Anthropic`.",
						},
						"default_base_url": schema.StringAttribute{
							Computed:    true,
							Description: "The default API base URL for the provider.",
						},
						"models": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The models available from this provider.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.StringAttribute{
										Computed:    true,
										Description: "The model identifier, e.g. `claude-sonnet-4-20250514`.",
									},
									"display_name": schema.StringAttribute{
										Computed:    true,
										Description: "The human-readable name of the model, e.g. `Claude Sonnet 4`.",
									},
									"provider_id": schema.StringAttribute{
										Computed:    true,
										Description: "The ID of the provider this model belongs to.",
									},
								},
							},
						},
					},
				},
			},
			"total": schema.Int64Attribute{
				Computed:    true,
				Description: "The total number of providers returned.",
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

func (d *DataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Reading Fastly AI Runtime Control providers")

	remote, err := aiprovider.List(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("Error listing AI Runtime Control providers", err.Error())
		return
	}

	var providers []aiprovider.Provider
	if remote != nil {
		providers = remote.Data
	}

	state := Flatten(providers)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func Flatten(providers []aiprovider.Provider) DataSourceModel {
	out := make([]ProviderModel, 0, len(providers))
	ids := make([]string, 0, len(providers))
	for _, p := range providers {
		ids = append(ids, p.ID)

		models := make([]ModelModel, 0, len(p.Models))
		for _, m := range p.Models {
			models = append(models, ModelModel{
				ID:          types.StringValue(m.ID),
				DisplayName: types.StringValue(m.DisplayName),
				ProviderID:  types.StringValue(m.ProviderID),
			})
		}

		out = append(out, ProviderModel{
			ID:             types.StringValue(p.ID),
			DisplayName:    types.StringValue(p.DisplayName),
			DefaultBaseURL: types.StringValue(p.DefaultBaseURL),
			Models:         models,
		})
	}

	return DataSourceModel{
		ID:        types.StringValue(idhash.HashIDs(ids)),
		Providers: out,
		Total:     types.Int64Value(int64(len(out))),
	}
}
