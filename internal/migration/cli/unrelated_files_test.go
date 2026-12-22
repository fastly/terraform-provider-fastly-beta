package cli

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A write must touch only files that hold migrated configuration. Every
// other file keeps its bytes and permissions, and a second run is a no-op.
func TestMigrateWriteLeavesUnrelatedFilesAlone(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	service := []byte(`# Edge service.
resource "fastly_service_vcl" "demo" {
  name = "demo" # inline comment

  backend {
    name    = "origin"
    address = var.origin
  }
}
`)
	unrelated := map[string]struct {
		data []byte
		mode fs.FileMode
	}{
		"network.tf": {[]byte(`# Not a Fastly resource.
resource "aws_s3_bucket" "logs" {
  bucket = "${var.prefix}-logs" # keep interpolation
}

variable "origin" {
  type = string
}

variable "prefix" {
  type = string
}
`), 0o640},
		"terraform.tfvars":  {[]byte("origin = \"origin.example.com\"\nprefix = \"edge\"\n"), 0o600},
		"README.md":         {[]byte("# Edge\n\nfastly_service_vcl.demo is documented here.\n"), 0o644},
		"scripts/deploy.sh": {[]byte("#!/bin/sh\nterraform apply\n"), 0o750},
	}
	if err := writeConfigFile(filepath.Join(dir, "main.tf"), service); err != nil {
		t.Fatal(err)
	}
	for name, file := range unrelated {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, file.data, file.mode); err != nil {
			t.Fatal(err)
		}
		// Apply the mode explicitly so the umask cannot change it.
		if err := os.Chmod(path, file.mode); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	if err != nil {
		t.Fatal(err)
	}

	run := func() string {
		t.Helper()
		var out bytes.Buffer
		cmd := NewCommand(Config{Writer: &out, ErrWriter: &out})
		if err := cmd.Run(context.Background(), []string{commandName, "migrate", "--write", "--backup-dir", backups, dir}); err != nil {
			t.Fatalf("write failed: %v\n%s", err, &out)
		}
		return out.String()
	}
	run()

	for name, file := range unrelated {
		path := filepath.Join(dir, name)
		got, err := os.ReadFile(path) // #nosec G304 -- test fixture paths
		if err != nil || !bytes.Equal(got, file.data) {
			t.Errorf("%s changed", name)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != file.mode {
			t.Errorf("%s mode changed: %v", name, info.Mode().Perm())
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl")); err != nil || !bytes.Equal(got, lock) {
		t.Error("lock file changed")
	}
	main, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(string(service), "fastly_service_vcl", "fastly_service_cdn_auto", 1); string(main) != want {
		t.Errorf("main.tf lost comments or unaffected expressions:\n%s", main)
	}
	if out := run(); !strings.Contains(out, "Migration complete: no changes necessary.") {
		t.Errorf("second run proposed edits:\n%s", out)
	}
}
