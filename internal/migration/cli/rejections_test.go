package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// plannerOnlyRejections are found while compiling edits, so analyze alone
// does not report them.
var plannerOnlyRejections = map[string]bool{
	"duplicate_resource": true,
	"import_other_dup":   true,
	"moved_other_dup":    true,
}

// Each case must name the affected file, line and address, explain why the
// configuration is rejected and how to resolve it, and leave the project
// unchanged.
func TestMigrationRejectionDiagnostics(t *testing.T) {
	t.Parallel()
	cases, err := os.ReadDir(filepath.Join("testdata", "rejections"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no rejection cases")
	}
	for _, entry := range cases {
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := filepath.Join("testdata", "rejections", name)
			golden, err := os.ReadFile(filepath.Join(fixture, "diagnostics.golden")) // #nosec G304 -- repository-owned fixtures
			if err != nil {
				t.Fatal(err)
			}
			inputs, err := filepath.Glob(filepath.Join(fixture, "*.tf"))
			if err != nil || len(inputs) == 0 {
				t.Fatalf("no inputs: %v", err)
			}
			// Names Terraform projects ignore, such as override.tf, are stored
			// with a .fixture suffix so they are committed.
			renamed, err := filepath.Glob(filepath.Join(fixture, "*.tf.fixture"))
			if err != nil {
				t.Fatal(err)
			}
			inputs = append(inputs, renamed...)
			dir, backup := t.TempDir(), privateBackupDir(t)
			files := map[string][]byte{
				".terraform.lock.hcl": []byte("provider \"registry.terraform.io/fastly/fastly\" {\n  version = \"9.1.0\"\n}\n"),
			}
			for _, input := range inputs {
				data, err := os.ReadFile(input) // #nosec G304 -- repository-owned fixtures
				if err != nil {
					t.Fatal(err)
				}
				files[strings.TrimSuffix(filepath.Base(input), ".fixture")] = data
			}
			for file, data := range files {
				if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{{"analyze"}, {"migrate", "--dry-run"}, {"migrate", "--write", "--backup-dir", backup}} {
				var out bytes.Buffer
				argv := append(append([]string{commandName}, args...), dir)
				err := NewCommand(Config{Writer: &out, ErrWriter: &out}).Run(t.Context(), argv)
				if args[0] == "migrate" || !plannerOnlyRejections[name] {
					var exit exitError
					if !errors.As(err, &exit) || exit.code != exitCodeAnalysisBlocked || !strings.Contains(out.String(), string(golden)) {
						t.Fatalf("%v: %v\n%s", args, err, &out)
					}
				}
				if strings.Contains(out.String(), "SYNTHETICID") {
					t.Fatalf("%v: import ID appeared in output", args)
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != len(files) {
					t.Fatalf("%v: project file set changed: %v, %v", args, entries, err)
				}
				for file, before := range files {
					got, err := os.ReadFile(filepath.Join(dir, file))
					if err != nil || !bytes.Equal(got, before) {
						t.Fatalf("%v: %s changed", args, file)
					}
				}
				backups, err := os.ReadDir(backup)
				if err != nil || len(backups) != 0 {
					t.Fatalf("%v: blocked command initialized backups: %v, %v", args, backups, err)
				}
			}
		})
	}
}
