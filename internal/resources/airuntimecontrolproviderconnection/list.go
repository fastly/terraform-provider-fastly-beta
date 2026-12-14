package airuntimecontrolproviderconnection

import (
	"context"

	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resourceidentity"
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	fastly "github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
)

var (
	_ list.ListResource              = &ListResource{}
	_ list.ListResourceWithConfigure = &ListResource{}
)

type ListResource struct {
	client *fastly.Client
}

func NewListResource() list.ListResource {
	return &ListResource{}
}

func (l *ListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + typeNameSuffix
}

func (l *ListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		Description: "List all Fastly AI Runtime Control provider connections accessible to the API token. Credentials are never returned, so `authentication` must be added to the generated configuration.",
	}
}

func (l *ListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	data, diags := fastlyclient.FromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || data == nil {
		return
	}
	l.client = data.Client
}

func (l *ListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	tflog.Debug(ctx, "Listing Fastly AI Runtime Control provider connections")

	remote, err := providerconnection.List(ctx, l.client, &providerconnection.ListInput{})
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error listing AI Runtime Control provider connections", err.Error())
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}

	var connections []providerconnection.ProviderConnection
	if remote != nil {
		connections = remote.Data
	}

	stream.Results = func(push func(list.ListResult) bool) {
		var count int64
		for i := range connections {
			pc := &connections[i]
			if pc.ID == "" || pc.DeletedAt != nil {
				continue
			}
			if req.Limit > 0 && count >= req.Limit {
				return
			}
			count++

			result := req.NewListResult(ctx)
			result.DisplayName = service.ToGeneratedResourceName(pc.Name, pc.ID)
			result.Diagnostics.Append(result.Identity.Set(ctx, resourceidentity.AIRuntimeControlObject(types.StringValue(pc.ID)))...)

			if req.IncludeResource {
				model, diags := FlattenToModel(ctx, pc, types.ObjectNull(authenticationAttrTypes))
				result.Diagnostics.Append(diags...)
				if !diags.HasError() {
					result.Diagnostics.Append(result.Resource.Set(ctx, &model)...)
				}
			}

			if !push(result) {
				return
			}
		}
	}
}
