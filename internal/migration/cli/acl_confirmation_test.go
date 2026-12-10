package cli

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestComputeACLForgetPromptListsOnlyUnmanagedAddresses(t *testing.T) {
	aclWorkspace(t, "true")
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

Existing entries will remain unchanged in Fastly.

If Terraform recreates these ACLs in the future, it will no longer
populate them with the originally configured entries.

Type 'forget' to confirm:
`
	if prompt.String() != want || strings.Contains(preview.String(), "Type 'forget' to confirm:") {
		t.Fatalf("unexpected confirmation: %q", prompt.String())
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
