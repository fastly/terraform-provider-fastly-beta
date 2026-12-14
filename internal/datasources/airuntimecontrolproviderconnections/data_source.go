package airuntimecontrolproviderconnections

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/idhash"
)

var _ datasource.DataSource = &DataSource{}

type DataSource struct {
	client *fastly.Client
}

type DataSourceModel struct {
	ID                  types.String              `tfsdk:"id"`
	ProviderConnections []ProviderConnectionModel `tfsdk:"provider_connections"`
	Total               types.Int64               `tfsdk:"total"`
}

type ProviderConnectionModel struct {
	ID        types.String   `tfsdk:"id"`
	Name      types.String   `tfsdk:"name"`
	AuthType  types.String   `tfsdk:"auth_type"`
	Models    []types.String `tfsdk:"models"`
	BaseURL   types.String   `tfsdk:"base_url"`
	Region    types.String   `tfsdk:"region"`
	SecretID  types.String   `tfsdk:"secret_id"`
	CreatedAt types.String   `tfsdk:"created_at"`
	UpdatedAt types.String   `tfsdk:"updated_at"`
}

func NewDataSource() datasource.DataSource {
	return &DataSource{}
}

func (d *DataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ai_runtime_control_provider_connections"
}

func (d *DataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}

	resp.Schema = schema.Schema{
		Description: "Use this data source to retrieve the Fastly AI Runtime Control provider connections configured for your account. Credentials are never returned.",
		Attributes: map[string]schema.Attribute{
			"id": str("Terraform data source identifier."),
			"provider_connections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The provider connections configured for your account.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":        str("The ID of the provider connection."),
						"name":      str("The display name of the provider connection."),
						"auth_type": str("How AI Runtime Control authenticates with the provider. One of `api-key`, `aws-iam`, or `gcp-iam`."),
						"models": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The AI model identifiers this provider connection is allowed to use.",
						},
						"base_url":   str("The base URL of the provider's API. Only set for `api-key` connections."),
						"region":     str("The cloud region API requests are sent to. Only set for `aws-iam` and `gcp-iam` connections."),
						"secret_id":  str("An opaque identifier for the secret material backing this provider connection. Not the secret itself."),
						"created_at": str("Timestamp (UTC) of when the provider connection was created."),
						"updated_at": str("Timestamp (UTC) of when the provider connection was last updated."),
					},
				},
			},
			"total": schema.Int64Attribute{
				Computed:    true,
				Description: "The total number of provider connections returned.",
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
	tflog.Debug(ctx, "Reading Fastly AI Runtime Control provider connections")

	remote, err := providerconnection.List(ctx, d.client, &providerconnection.ListInput{})
	if err != nil {
		resp.Diagnostics.AddError("Error listing AI Runtime Control provider connections", err.Error())
		return
	}

	var connections []providerconnection.ProviderConnection
	if remote != nil {
		connections = remote.Data
	}

	state := Flatten(connections)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func Flatten(connections []providerconnection.ProviderConnection) DataSourceModel {
	out := make([]ProviderConnectionModel, 0, len(connections))
	ids := make([]string, 0, len(connections))
	for _, pc := range connections {
		ids = append(ids, pc.ID)

		models := slices.Sorted(slices.Values(pc.Models))
		modelValues := make([]types.String, 0, len(models))
		for _, m := range models {
			modelValues = append(modelValues, types.StringValue(m))
		}

		out = append(out, ProviderConnectionModel{
			ID:        types.StringValue(pc.ID),
			Name:      types.StringValue(pc.Name),
			AuthType:  types.StringValue(pc.AuthType),
			Models:    modelValues,
			BaseURL:   stringOrNull(pc.BaseURL),
			Region:    stringOrNull(pc.Region),
			SecretID:  types.StringValue(pc.SecretID),
			CreatedAt: types.StringValue(pc.CreatedAt),
			UpdatedAt: types.StringValue(pc.UpdatedAt),
		})
	}

	return DataSourceModel{
		ID:                  types.StringValue(idhash.HashIDs(ids)),
		ProviderConnections: out,
		Total:               types.Int64Value(int64(len(out))),
	}
}

func stringOrNull(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}
