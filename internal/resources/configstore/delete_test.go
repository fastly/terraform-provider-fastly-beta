package configstore

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/fastly/go-fastly/v19/fastly"
)

func TestDeleteChecksStoreContents(t *testing.T) {
	const parent = "/resources/stores/config/abc"
	const list = "GET " + parent + "/items"
	const lookup = "GET " + parent
	const remove = "DELETE " + parent

	for _, tc := range []struct {
		name                       string
		listCode, getCode, delCode int
		body                       string
		requests                   []string
		wantError                  string
	}{
		{"empty", 200, 0, 200, "[]", []string{list, remove}, ""},
		{"nonempty", 200, 0, 0, `[{"item_key":"external","item_value":"private-value"}]`, []string{list}, "Cannot delete a non-empty Config Store"},
		{"unreadable", 403, 0, 0, "{}", []string{list}, "Cannot verify that the Config Store is empty"},
		{"missing list", 200, 0, 0, "null", []string{list}, "Cannot verify that the Config Store is empty"},
		{"missing listing on existing store", 404, 200, 0, "{}", []string{list, lookup}, "Cannot verify that the Config Store is empty"},
		{"store already gone", 404, 404, 0, "{}", []string{list, lookup}, ""},
		{"gone after listing", 200, 0, 404, "[]", []string{list, remove}, ""},
		{"delete denied", 200, 0, 403, "[]", []string{list, remove}, "Error deleting Config Store"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				call := req.Method + " " + req.URL.Path
				requests = append(requests, call)
				code, body := 0, "{}"
				switch call {
				case list:
					code, body = tc.listCode, tc.body
				case lookup:
					code = tc.getCode
				case remove:
					code = tc.delCode
				}
				if code == 0 {
					t.Errorf("unexpected request %s", call)
					code = http.StatusBadRequest
				}
				w.WriteHeader(code)
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			client, err := fastly.NewClientForEndpoint("test", server.URL)
			require.NoError(t, err)
			r := &Resource{client: client}
			var schema resource.SchemaResponse
			r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
			state := tfsdk.State{Schema: schema.Schema}
			require.Empty(t, state.Set(t.Context(), Model{ID: types.StringValue("abc"), Name: types.StringValue("test")}))
			var resp resource.DeleteResponse
			r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
			require.Equal(t, tc.requests, requests)
			if tc.wantError == "" {
				require.Empty(t, resp.Diagnostics)
			} else {
				require.Len(t, resp.Diagnostics.Errors(), 1)
				require.Equal(t, tc.wantError, resp.Diagnostics.Errors()[0].Summary())
				require.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), "private-value")
			}
		})
	}
}
