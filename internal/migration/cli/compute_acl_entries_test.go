package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeACLEntriesCommandsBlockBeforeWriting(t *testing.T) {
	for _, flag := range []string{"", "manage_entries = false", "manage_entries = var.owner"} {
		dir := t.TempDir()
		source := "resource \"fastly_compute_acl_entries\" \"members\" {\n" + flag + "\n}\n"
		path := filepath.Join(dir, "main.tf")
		if err := writeConfigFile(path, []byte(source)); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"analyze"}, {"migrate", "--dry-run"}, {"migrate", "--write"}} {
			var output bytes.Buffer
			cmd := NewCommand(Config{Writer: &output, ErrWriter: &output})
			argv := append([]string{commandName}, args...)
			err := cmd.Run(context.Background(), append(argv, dir))
			var code interface{ ExitCode() int }
			if !errors.As(err, &code) || code.ExitCode() != exitCodeAnalysisBlocked ||
				!strings.Contains(output.String(), "fastly_compute_acl_entries.members") {
				t.Fatalf("%v: error %v, output %s", args, err, output.String())
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != source {
				t.Fatalf("source changed for %v", args)
			}
			if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
				t.Fatalf("unexpected migration.tf for %v", args)
			}
		}
	}
}
