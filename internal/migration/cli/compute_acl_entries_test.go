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

func TestAnalyzeUnmatchedComputeACLCollectionReportsPlanLocation(t *testing.T) {
	t.Parallel()

	// The saved plan includes a collection that is absent from this project.
	dir := t.TempDir()
	planFile := filepath.Join("..", "migrate", "testdata", "compute_acl_entries", "legacy-plan.json")
	var output bytes.Buffer
	cmd := NewCommand(Config{Writer: &output, ErrWriter: &output})
	err := cmd.Run(t.Context(), []string{commandName, "analyze", "--legacy-plan", planFile, dir})
	var code interface{ ExitCode() int }
	if !errors.As(err, &code) || code.ExitCode() != exitCodeAnalysisBlocked {
		t.Fatalf("expected blocked analysis, got %v; output: %s", err, &output)
	}
	want := "legacy-plan.json:1:1 Legacy plan contains an unmatched collection: fastly_compute_acl_entries.members"
	if !strings.Contains(output.String(), want) {
		t.Fatalf("missing diagnostic %q in output:\n%s", want, &output)
	}
}
