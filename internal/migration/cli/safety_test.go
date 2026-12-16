package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationSafetyDiagnostics(t *testing.T) {
	dir := t.TempDir()
	backup := privateBackupDir(t)
	source, err := os.ReadFile("testdata/safety/blocked.tf")
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("testdata/safety/diagnostics.golden")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"blocked.tf":          source,
		"eligible.tf":         []byte(`resource "fastly_compute_acl" "eligible" { name = "eligible" }`),
		".terraform.lock.hcl": []byte(`provider "registry.terraform.io/fastly/fastly" { version = "10.3.0" }`),
	}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"analyze"}, {"migrate", "--dry-run"}, {"migrate", "--write", "--backup-dir", backup}} {
		var out bytes.Buffer
		argv := append([]string{commandName}, args...)
		err := NewCommand(Config{Writer: &out, ErrWriter: &out}).Run(t.Context(), append(argv, dir))
		var exit exitError
		if !errors.As(err, &exit) || exit.code != exitCodeAnalysisBlocked || !strings.Contains(out.String(), string(golden)) ||
			strings.Contains(out.String(), "must-never-appear") {
			t.Fatalf("%v: %v\n%s", args, err, &out)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != len(files) {
			t.Fatalf("project file set changed: %v, %v", entries, err)
		}
		for file, before := range files {
			got, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil || !bytes.Equal(got, before) {
				t.Fatalf("%s changed during %v: %v", file, args, err)
			}
		}
		backups, err := os.ReadDir(backup)
		if err != nil || len(backups) != 0 {
			t.Fatalf("blocked command initialized backups: %v, %v", backups, err)
		}
	}
}
