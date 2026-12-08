package importadopt_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly"
	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/aclentries"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cdnaclentries"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/configstoreitems"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicedictionaryitems"
)

// fakeAPI serves the list endpoint of every collection resource from one
// shared member list, so tests can add remote members between reads.
type fakeAPI struct {
	members []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var body any
	switch r.URL.Path {
	case "/service/svc/acl/acl/entries":
		entries := make([]map[string]any, 0, len(f.members))
		for i, m := range f.members {
			entries = append(entries, map[string]any{"id": fmt.Sprintf("e%d", i), "ip": m, "subnet": 32, "negated": false})
		}
		body = entries
	case "/resources/acls/cacl/entries":
		entries := make([]map[string]string, 0, len(f.members))
		for _, m := range f.members {
			entries = append(entries, map[string]string{"prefix": m + "/32", "action": "ALLOW"})
		}
		body = map[string]any{"entries": entries, "meta": map[string]any{"next_cursor": ""}}
	case "/resources/stores/config/store/items", "/service/svc/dictionary/dict/items":
		items := make([]map[string]string, 0, len(f.members))
		for _, m := range f.members {
			items = append(items, map[string]string{"item_key": m, "item_value": "v"})
		}
		body = items
	default:
		http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

type testProvider struct {
	data *fastlyclient.Data
}

func (p *testProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "fastly"
}

func (p *testProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {}

func (p *testProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.data
}

func (p *testProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		aclentries.NewResource,
		cdnaclentries.NewResource,
		configstoreitems.NewResource,
		servicedictionaryitems.NewResource,
	}
}

func (p *testProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }

type collectionCase struct {
	typeName    string
	newResource func() resource.Resource
	importID    string
	idAttrs     map[string]string
	collection  string
	// owned returns a collection value holding only the given remote members.
	owned func(members ...string) any
	// key maps a remote member to the identifier members() reports for it.
	key func(member string) string
}

func ipKey(member string) string { return member + "/32" }

func identityKey(member string) string { return member }

func ipOwned(members ...string) any {
	entries := make(map[string]string, len(members))
	for _, m := range members {
		entries[m+"/32"] = "ALLOW"
	}
	return entries
}

func keyOwned(members ...string) any {
	items := make(map[string]string, len(members))
	for _, m := range members {
		items[m] = "v"
	}
	return items
}

func cdnOwned(members ...string) any {
	entries := make([]cdnaclentries.EntryModel, 0, len(members))
	for _, m := range members {
		var e cdnaclentries.EntryModel
		e.IP = types.StringValue(m)
		e.Subnet = types.Int64Value(32)
		entries = append(entries, e)
	}
	return entries
}

var collectionCases = []collectionCase{
	{
		typeName:    "fastly_acl_entries",
		newResource: aclentries.NewResource,
		importID:    "cacl/entries",
		idAttrs:     map[string]string{"id": "cacl/entries", "acl_id": "cacl"},
		collection:  "entries",
		owned:       ipOwned,
		key:         ipKey,
	},
	{
		typeName:    "fastly_service_cdn_acl_entries",
		newResource: cdnaclentries.NewResource,
		importID:    "svc/acl",
		idAttrs:     map[string]string{"id": "svc/acl", "service_id": "svc", "acl_id": "acl"},
		collection:  "entry",
		owned:       cdnOwned,
		key:         identityKey,
	},
	{
		typeName:    "fastly_configstore_items",
		newResource: configstoreitems.NewResource,
		importID:    "store/items",
		idAttrs:     map[string]string{"id": "store/items", "store_id": "store"},
		collection:  "items",
		owned:       keyOwned,
		key:         identityKey,
	},
	{
		typeName:    "fastly_service_dictionary_items",
		newResource: servicedictionaryitems.NewResource,
		importID:    "svc/dict",
		idAttrs:     map[string]string{"id": "svc/dict", "service_id": "svc", "dictionary_id": "dict"},
		collection:  "items",
		owned:       keyOwned,
		key:         identityKey,
	},
}

func newServer(t *testing.T, api http.Handler) tfprotov6.ProviderServer {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	client, err := fastly.NewClientForEndpoint("test-key", srv.URL)
	require.NoError(t, err)

	server, err := providerserver.NewProtocol6WithError(&testProvider{data: &fastlyclient.Data{Client: client}})()
	require.NoError(t, err)

	emptyConfig, err := tfprotov6.NewDynamicValue(tftypes.Object{}, tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{}))
	require.NoError(t, err)
	resp, err := server.ConfigureProvider(context.Background(), &tfprotov6.ConfigureProviderRequest{Config: &emptyConfig})
	require.NoError(t, err)
	requireNoErrors(t, resp.Diagnostics)
	return server
}

func requireNoErrors(t *testing.T, diags []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diags {
		require.NotEqual(t, tfprotov6.DiagnosticSeverityError, d.Severity, "%s: %s", d.Summary, d.Detail)
	}
}

func resourceSchema(t *testing.T, c collectionCase) tfsdk.State {
	t.Helper()
	var resp resource.SchemaResponse
	c.newResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return tfsdk.State{
		Schema: resp.Schema,
		Raw:    tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil),
	}
}

// unknownCollection asks stateWith for an unknown collection value.
type unknownCollection struct{}

// stateWith builds prior state as a create or an earlier refresh would leave it.
func stateWith(t *testing.T, c collectionCase, collection any) *tfprotov6.DynamicValue {
	t.Helper()
	ctx := context.Background()
	state := resourceSchema(t, c)
	for name, value := range c.idAttrs {
		require.False(t, state.SetAttribute(ctx, path.Root(name), value).HasError())
	}
	if _, ok := collection.(unknownCollection); ok {
		typ, diags := state.Schema.TypeAtPath(ctx, path.Root(c.collection))
		require.False(t, diags.HasError())
		unknown, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), tftypes.UnknownValue))
		require.NoError(t, err)
		collection = unknown
	}
	if collection != nil {
		require.False(t, state.SetAttribute(ctx, path.Root(c.collection), collection).HasError())
	}
	dv, err := tfprotov6.NewDynamicValue(state.Raw.Type(), state.Raw)
	require.NoError(t, err)
	return &dv
}

func read(t *testing.T, server tfprotov6.ProviderServer, c collectionCase, state *tfprotov6.DynamicValue, private []byte) *tfprotov6.ReadResourceResponse {
	t.Helper()
	resp, err := server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     c.typeName,
		CurrentState: state,
		Private:      private,
	})
	require.NoError(t, err)
	requireNoErrors(t, resp.Diagnostics)
	return resp
}

// members returns the sorted identifiers of the collection's members, failing
// on a null collection: a null collection is indistinguishable from "never
// refreshed".
func members(t *testing.T, c collectionCase, state *tfprotov6.DynamicValue) []string {
	t.Helper()
	raw, err := state.Unmarshal(resourceSchema(t, c).Raw.Type())
	require.NoError(t, err)
	var attrs map[string]tftypes.Value
	require.NoError(t, raw.As(&attrs))
	value := attrs[c.collection]
	require.False(t, value.IsNull(), "%s is null", c.collection)

	keys := []string{}
	if value.Type().Is(tftypes.Set{}) {
		var elems []tftypes.Value
		require.NoError(t, value.As(&elems))
		for _, elem := range elems {
			var entry map[string]tftypes.Value
			require.NoError(t, elem.As(&entry))
			var ip string
			require.NoError(t, entry["ip"].As(&ip))
			keys = append(keys, ip)
		}
	} else {
		var elems map[string]tftypes.Value
		require.NoError(t, value.As(&elems))
		for k := range elems {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// keys returns the sorted identifiers members() should report for the given
// remote members.
func keys(c collectionCase, members ...string) []string {
	result := make([]string, 0, len(members))
	for _, m := range members {
		result = append(result, c.key(m))
	}
	sort.Strings(result)
	return result
}

func TestImportAdoptsRemoteMembersOnlyOnce(t *testing.T) {
	for _, c := range collectionCases {
		t.Run(c.typeName, func(t *testing.T) {
			api := &fakeAPI{members: []string{"192.0.2.1", "192.0.2.2"}}
			server := newServer(t, api)

			imported, err := server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
				TypeName: c.typeName,
				ID:       c.importID,
			})
			require.NoError(t, err)
			requireNoErrors(t, imported.Diagnostics)
			require.Len(t, imported.ImportedResources, 1)

			first := read(t, server, c, imported.ImportedResources[0].State, imported.ImportedResources[0].Private)
			require.Equal(t, keys(c, "192.0.2.1", "192.0.2.2"), members(t, c, first.NewState))

			api.members = append(api.members, "192.0.2.3")
			second := read(t, server, c, first.NewState, first.Private)
			require.Equal(t, keys(c, "192.0.2.1", "192.0.2.2"), members(t, c, second.NewState), "refresh after import widened ownership")
		})
	}
}

func TestRefreshNeverWidensOwnership(t *testing.T) {
	tests := []struct {
		name  string
		owned func(c collectionCase) any
		want  []string
	}{
		{name: "partial ownership", owned: func(c collectionCase) any { return c.owned("192.0.2.1") }, want: []string{"192.0.2.1"}},
		{name: "empty ownership", owned: func(c collectionCase) any { return c.owned() }},
		{name: "null collection without import", owned: func(collectionCase) any { return nil }},
		{name: "unknown collection without import", owned: func(collectionCase) any { return unknownCollection{} }},
		{name: "owned member deleted remotely", owned: func(c collectionCase) any { return c.owned("192.0.2.9") }},
	}
	for _, c := range collectionCases {
		for _, tt := range tests {
			t.Run(c.typeName+"/"+tt.name, func(t *testing.T) {
				server := newServer(t, &fakeAPI{members: []string{"192.0.2.1", "192.0.2.2"}})

				refreshed := read(t, server, c, stateWith(t, c, tt.owned(c)), nil)
				want := keys(c, tt.want...)
				require.Equal(t, want, members(t, c, refreshed.NewState))

				again := read(t, server, c, refreshed.NewState, refreshed.Private)
				require.Equal(t, want, members(t, c, again.NewState), "second refresh changed ownership")
			})
		}
	}
}
