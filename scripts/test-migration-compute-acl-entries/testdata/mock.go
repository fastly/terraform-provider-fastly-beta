// Minimal loopback Fastly endpoint for the Terraform state transition test.
package main

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
)

func main() {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method, r.URL.Path)
		if r.Method != http.MethodGet {
			http.Error(w, "Unexpected request", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/resources/stores/config/abc123":
			fmt.Fprint(w, `{"id":"abc123","name":"migration_store"}`)
		case "/resources/stores/config/abc123/items":
			fmt.Fprint(w, `[{"store_id":"abc123","item_key":"greeting","item_value":"fixture-private-value"},{"store_id":"abc123","item_key":"blank","item_value":""}]`)
		case "/resources/acls/abc123":
			fmt.Fprint(w, `{"id":"abc123","name":"example"}`)
		case "/resources/acls/abc123/entries":
			fmt.Fprint(w, `{"entries":[{"prefix":"192.0.2.0/24","action":"BLOCK"},{"prefix":"2001:db8::/64","action":"ALLOW"}],"meta":{"next_cursor":""}}`)
		default:
			http.NotFound(w, r)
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
