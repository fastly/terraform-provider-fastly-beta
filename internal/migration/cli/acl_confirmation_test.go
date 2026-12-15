package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMixedCollectionForgetPromptListsOnlyUnmanagedAddresses(t *testing.T) {
	managedStore, err := os.ReadFile(filepath.Join("..", "migrate", "testdata", "configstore_entries", "managed.tf"))
	if err != nil {
		t.Fatal(err)
	}

	cdn := make(map[string][]byte)
	for dst, path := range map[string]string{"service.tf": "traffic/cdn_containers/legacy.tf", "cdn.tf": "cdn_acl_entries/managed.tf", "dict.tf": "dictionary_items/managed.tf"} {
		data, err := os.ReadFile(filepath.Join("..", "migrate", "testdata", path))
		if err != nil {
			t.Fatal(err)
		}
		if dst == "cdn.tf" {
			data = bytes.Replace(data, []byte("manage_entries = true"), []byte("manage_entries = false"), 1)
		}
		if dst == "dict.tf" {
			data = bytes.Replace(data, []byte("manage_items = true"), []byte("manage_items = false"), 1)
		}
		cdn[dst] = data
	}
	aclWorkspace(t, "true")
	for name, data := range cdn {
		if err := writeConfigFile(name, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeConfigFile("managed-store.tf", managedStore); err != nil {
		t.Fatal(err)
	}
	managed, err := os.ReadFile("main.tf")
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"first", "second"} {
		source := strings.NewReplacer("example", label, "members", label, "= true", "= false").Replace(string(managed))
		if err := writeConfigFile(label+".tf", []byte(source)); err != nil {
			t.Fatal(err)
		}
	}

	const store = `resource "fastly_configstore" "bootstrap" { name = "bootstrap" }
resource "fastly_configstore_entries" "first" {
  store_id = fastly_configstore.bootstrap.id
  entries = { private_key = "private-test-value" }
}
`
	if err := writeConfigFile("store.tf", []byte(store)); err != nil {
		t.Fatal(err)
	}
	before := make(map[string]string)
	for _, file := range []string{"main.tf", "first.tf", "second.tf", "store.tf", "managed-store.tf", "service.tf", "cdn.tf", "dict.tf", ".terraform.lock.hcl", "terraform.tfstate"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before[file] = string(data)
	}
	for _, args := range [][]string{{"analyze", "."}, {"migrate", "--dry-run", "."}, {"migrate", "--write", "."}} {
		_, err := runACLCommand(t, "decline\n", args...)
		if (err != nil) != (args[1] == "--write") {
			t.Fatalf("%v: %v", args, err)
		}
		for file, want := range before {
			data, err := os.ReadFile(file)
			if err != nil || string(data) != want {
				t.Fatalf("modified %s", file)
			}
		}
		if _, err := os.Stat("migration.tf"); !os.IsNotExist(err) {
			t.Fatal("unexpected migration.tf")
		}
	}
	// A redirected preview must not hide the addresses being confirmed.
	var preview, prompt bytes.Buffer
	cmd := NewCommand(Config{Reader: strings.NewReader("forget\n"), Writer: &preview, ErrWriter: &prompt})
	if err := cmd.Run(t.Context(), []string{commandName, "migrate", "--write", "."}); err != nil {
		t.Fatalf("write: %v\n%s\n%s", err, &preview, &prompt)
	}
	const want = `The following unmanaged collections will be removed from Terraform
management:

  fastly_compute_acl_entries.first
  fastly_compute_acl_entries.second
  fastly_configstore_entries.first
  fastly_service_acl_entries.members
  fastly_service_dictionary_items.members

Existing entries will remain unchanged in Fastly.

If Terraform recreates the parent resources in the future, it will no longer
populate them with the originally configured entries.

Type 'forget' to confirm:
`
	if prompt.String() != want || strings.Contains(preview.String(), "Type 'forget' to confirm:") {
		t.Fatalf("unexpected confirmation: %q", prompt.String())
	}
	if strings.Contains(preview.String(), "private-test-value") {
		t.Fatal("value leaked in write preview")
	}
	if out, err := runACLCommand(t, "", "migrate", "--write", "."); err != nil || !strings.Contains(out, "no changes necessary") {
		t.Fatalf("retry: %v", err)
	}
}

// Accept the prompt heading but truncate the first collection address.
type shortACLAddressWriter struct{}

func (shortACLAddressWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("fastly_compute_acl_entries.")) {
		return len(p) - 1, nil
	}
	return len(p), nil
}

func TestComputeACLForgetPromptFailureStopsWrite(t *testing.T) {
	aclWorkspace(t, "false")
	before, err := os.ReadFile("main.tf")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader("forget\n")
	var preview bytes.Buffer
	cmd := NewCommand(Config{Reader: input, Writer: &preview, ErrWriter: shortACLAddressWriter{}})
	err = cmd.Run(t.Context(), []string{commandName, "migrate", "--write", "."})
	var code interface{ ExitCode() int }
	if !errors.As(err, &code) || code.ExitCode() != exitCodeFailure || input.Len() != len("forget\n") {
		t.Fatalf("expected output failure before confirmation, got %v", err)
	}
	if after, err := os.ReadFile("main.tf"); err != nil || !bytes.Equal(after, before) {
		t.Fatal("failed confirmation modified configuration")
	}
	if _, err := os.Stat("migration.tf"); !os.IsNotExist(err) {
		t.Fatal("failed confirmation created migration.tf")
	}
}
