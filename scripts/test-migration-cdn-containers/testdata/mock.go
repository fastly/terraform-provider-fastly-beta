// Local read-only service for the Terraform migration test.
package main

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
)

func main() {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method, r.URL.Path)
		if r.Method != http.MethodGet {
			http.Error(w, "unexpected write", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		const version = "/service/SID123/version/7/"
		switch r.URL.Path {
		case "/service/SID123/details":
			fmt.Fprint(w, `{"id":"SID123","name":"cdn-containers-migration","comment":"Managed by Terraform","type":"vcl","active_version":{"number":7,"active":true}}`)
		case "/service/SID123/acl/A2/entries":
			fmt.Fprint(w, `[{"id":"E1","ip":"192.0.2.0","subnet":24,"negated":true,"comment":"migration-test"},{"id":"E2","ip":"2001:db8::","subnet":64,"negated":false}]`)
		case "/service/SID123/dictionary/D1/items":
			fmt.Fprint(w, `[{"item_key":"bootstrap","item_value":"fixture-private-value"},{"item_key":"blank","item_value":""}]`)
		case version + "domain":
			fmt.Fprint(w, `[{"name":"cdn-containers-migration.example.com"}]`)
		case version + "backend":
			fmt.Fprint(w, `[{"name":"origin","address":"www.example.com","port":443}]`)
		case version + "acl":
			fmt.Fprint(w, `[{"name":"z_blocked","id":"A2"},{"name":"a_trusted","id":"A1"}]`)
		case version + "dictionary":
			fmt.Fprint(w, `[{"name":"z_private","id":"D2","write_only":true},{"name":"a_config","id":"D1","write_only":false}]`)
		default:
			if !strings.HasPrefix(r.URL.Path, version) {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, "[]")
		}
	}))
	defer server.Close()

	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile("cert.pem", cert, 0o600); err != nil {
		panic(err)
	}
	if err := os.WriteFile("endpoint", []byte(server.URL+"\n"), 0o600); err != nil {
		panic(err)
	}
	select {}
}
