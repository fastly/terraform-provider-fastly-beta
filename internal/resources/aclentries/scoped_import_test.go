package aclentries

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly"
)

func TestScopedImport(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/resources/acls/example/entries" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Query().Get("cursor") {
		case "":
			_, _ = w.Write([]byte(`{"entries":[{"prefix":"198.51.100.0/24","action":"ALLOW"}],"meta":{"next_cursor":"second"}}`))
		case "second":
			_, _ = w.Write([]byte(`{"entries":[{"prefix":"192.0.2.0/24","action":"BLOCK"}],"meta":{}}`))
		default:
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	client, err := fastly.NewClientForEndpoint("test-token", srv.URL)
	require.NoError(t, err)
	r := &Resource{client: client}
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	empty := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil)}
	for _, id := range []string{
		"example/entries?prefixes=", "example/entries?prefixes=::1/64",
		"example/entries?prefixes=192.0.2.0/24,192.0.2.0/24", "example/entries?prefixes=203.0.113.0/24",
	} {
		resp := resource.ImportStateResponse{State: empty}
		r.ImportState(ctx, resource.ImportStateRequest{ID: id}, &resp)
		require.True(t, resp.Diagnostics.HasError(), id)
		require.True(t, resp.State.Raw.IsNull(), id)
	}
	resp := resource.ImportStateResponse{State: empty}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "example/entries?prefixes=192.0.2.0/24"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	read := resource.ReadResponse{State: resp.State}
	r.Read(ctx, resource.ReadRequest{State: resp.State}, &read)
	require.False(t, read.Diagnostics.HasError(), read.Diagnostics)
	var model Model
	require.False(t, read.State.Get(ctx, &model).HasError())
	require.Equal(t, "example/entries", model.ID.ValueString())
	require.Equal(t, "example", model.ACLID.ValueString())
	require.Equal(t, map[string]string{"192.0.2.0/24": "BLOCK"}, expandEntries(ctx, model.Entries, &read.Diagnostics))
	// Original import form intentionally retains its existing adopt-all behavior.
	full := resource.ImportStateResponse{State: empty}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "example/entries"}, &full)
	require.False(t, full.Diagnostics.HasError(), full.Diagnostics)
	require.False(t, full.State.Get(ctx, &model).HasError())
	require.True(t, model.Entries.IsNull())
}
