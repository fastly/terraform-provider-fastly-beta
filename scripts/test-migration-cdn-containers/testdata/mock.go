// Local read-only service for the Terraform migration test.
package main

import (
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
)

// serveState stores the disposable Terraform HTTP backend fixture between requests.
func serveState(w http.ResponseWriter, r *http.Request) {
	const file = "backend-state.json"
	switch r.Method {
	case http.MethodGet:
		http.ServeFile(w, r, file)
	case http.MethodPost:
		state, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			http.Error(w, "cannot read fixture state", http.StatusBadRequest)
			return
		}
		if err := os.WriteFile(file, state, 0o600); err != nil {
			http.Error(w, "cannot store fixture state", http.StatusInternalServerError)
		}
	default:
		http.Error(w, "unsupported backend method", http.StatusMethodNotAllowed)
	}
}

func main() {
	stateBackend := len(os.Args) == 2 && os.Args[1] == "--state-backend"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method, r.URL.Path)
		if stateBackend && r.URL.Path == "/state" {
			serveState(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "unexpected write", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		const version = "/service/SID123/version/7/"
		// The product import test needs two distinguishable service identities.
		serviceID := "SID123"
		fixturePath := r.URL.Path
		if strings.HasPrefix(fixturePath, "/service/SID456/") {
			serviceID = "SID456"
			fixturePath = strings.Replace(fixturePath, "/SID456/", "/SID123/", 1)
		}
		switch fixturePath {
		case "/enabled-products/v1/domain_inspector/services/SID123", "/enabled-products/v1/domain_inspector/services/SID456":
			fmt.Fprintf(w, `{"product":{"id":"domain_inspector","object":"product"},"service":{"id":%q,"object":"service"}}`, strings.TrimPrefix(fixturePath, "/enabled-products/v1/domain_inspector/services/"))
		case "/service/SID123/details":
			fmt.Fprintf(w, `{"id":%q,"name":"cdn-containers-migration","comment":"Managed by Terraform","type":"vcl","active_version":{"number":7,"active":true}}`, serviceID)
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
			if !strings.HasPrefix(fixturePath, version) {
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
