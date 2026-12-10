package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func aclWorkspace(t *testing.T, mode string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Terraform executable fixture uses /bin/sh")
	}
	dir, private := t.TempDir(), t.TempDir()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	bin, err := filepath.Abs(filepath.Join("testdata", "acl"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(bin, "terraform"))
	if err != nil || info.Mode()&0o111 == 0 {
		t.Fatal("Terraform fixture must be executable")
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", private)
	t.Setenv("FASTLY_API_TOKEN", "")
	t.Setenv("FASTLY_API_KEY", "")
	t.Setenv("TF_CLI_ARGS_plan", "-refresh=false")
	t.Setenv("TF_VAR_owner", "false")
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "migrate", "testdata", path))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	source := read("compute_acl_unmanaged/before.tf")
	switch mode {
	case "true":
		source = read("compute_acl_entries/before/main.tf")
	case "variable":
		source = bytes.ReplaceAll(source, []byte("= false"), []byte("= var.owner"))
		source = append(source, []byte("\nvariable \"owner\" { default = true }\n")...)
	case "omitted":
		source = bytes.ReplaceAll(source, []byte("  manage_entries = false\n"), nil)
	}
	logPath := filepath.Join(private, "calls")
	t.Setenv("ACL_TEST_LOG", logPath)
	for path, content := range map[string][]byte{
		"main.tf":             source,
		".terraform.lock.hcl": read("compute_acl_entries/before/.terraform.lock.hcl"),
		"terraform.tfstate":   []byte("invalid private-test state"),
	} {
		if err := writeConfigFile(filepath.Join(root, path), content); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	return logPath
}

func runACLCommand(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	cmd := NewCommand(Config{Reader: strings.NewReader(input), Writer: &output, ErrWriter: &output})
	err := cmd.Run(t.Context(), append([]string{commandName}, args...))
	if strings.Contains(output.String(), "private-test") || strings.Contains(output.String(), "192.0.2.0") {
		t.Fatalf("unexpected disclosure during %v", args)
	}
	return output.String(), err
}

func TestComputeACLOfflineCommands(t *testing.T) {
	for _, mode := range []string{"true", "false", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			calls := aclWorkspace(t, mode)
			before, err := os.ReadFile("main.tf")
			if err != nil {
				t.Fatal(err)
			}
			input, warning := "forget\n", "no longer populate it with the originally configured entries"
			if mode == "true" {
				input, warning = "", "externally added prefixes will remain unmanaged"
			}
			for _, args := range [][]string{{"analyze", "."}, {"migrate", "--dry-run", "."}, {"migrate", "--write", "."}} {
				out, err := runACLCommand(t, input, args...)
				if err != nil || !strings.Contains(out, warning) {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				if args[1] != "--write" {
					got, err := os.ReadFile("main.tf")
					if err != nil || !bytes.Equal(got, before) || strings.Contains(out, "Type 'forget' to confirm:") {
						t.Fatalf("unexpected edit or confirmation for %v", args)
					}
				}
			}
			history, err := os.ReadFile("migration.tf")
			if err != nil || !bytes.Contains(history, []byte("from = fastly_compute_acl.example")) ||
				bytes.Contains(history, []byte("destroy = false")) != (mode != "true") ||
				bytes.Contains(history, []byte("to   = fastly_acl_entries.members")) != (mode == "true") {
				t.Fatalf("unexpected history: %v\n%s", err, history)
			}
			if out, err := runACLCommand(t, "", "migrate", "--write", "."); err != nil || !strings.Contains(out, "no changes necessary") {
				t.Fatalf("retry: %v\n%s", err, out)
			}
			if _, err := os.Stat(calls); !os.IsNotExist(err) {
				t.Fatal("offline migration invoked Terraform")
			}
			if got, err := os.ReadFile("terraform.tfstate"); err != nil || string(got) != "invalid private-test state" {
				t.Fatal("offline migration touched the state")
			}
		})
	}
}

func TestComputeACLOfflineDoesNotGuessVariableOwnership(t *testing.T) {
	calls := aclWorkspace(t, "variable")
	before, err := os.ReadFile("main.tf")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"analyze", "."}, {"migrate", "--dry-run", "."}, {"migrate", "--write", "."}} {
		out, err := runACLCommand(t, "forget\n", args...)
		var code interface{ ExitCode() int }
		if !errors.As(err, &code) || code.ExitCode() != exitCodeAnalysisBlocked ||
			!strings.Contains(out, "fastly_compute_acl_entries.members: manage_entries cannot be resolved offline") {
			t.Fatalf("expected an ownership blocker for %v: %v\n%s", args, err, out)
		}
	}
	if after, err := os.ReadFile("main.tf"); err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed the configuration despite ambiguous ownership")
	}
	for _, name := range []string{calls, "migration.tf"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %s", name)
		}
	}
}

func TestComputeACLParentOnlySkipsTerraform(t *testing.T) {
	calls := aclWorkspace(t, "false")
	if err := writeConfigFile("main.tf", []byte("resource \"fastly_compute_acl\" \"example\" { name = \"example\" }\n")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"analyze", "."}, {"migrate", "--dry-run", "."}, {"migrate", "--write", "."}} {
		if out, err := runACLCommand(t, "", args...); err != nil || strings.Contains(out, "Type 'forget' to confirm:") {
			t.Fatalf("unexpected ACL preflight: %v\n%s", err, out)
		}
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Fatal("parent-only project ran Terraform")
	}
}

func TestComputeACLDeclinedForgetLeavesFilesAlone(t *testing.T) {
	for _, tc := range []struct{ name, answer string }{
		{"closed input", ""},
		{"generic consent", "yes\n"},
		{"quoted keyword", "'forget'\n"},
		{"declined", "no\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := aclWorkspace(t, "false")
			before, err := os.ReadFile("main.tf")
			if err != nil {
				t.Fatal(err)
			}
			out, err := runACLCommand(t, tc.answer, "migrate", "--write", ".")
			var code interface{ ExitCode() int }
			if !errors.As(err, &code) || code.ExitCode() != exitCodeAnalysisBlocked || !strings.Contains(out, "Type 'forget' to confirm:") {
				t.Fatalf("expected confirmation: %v\n%s", err, out)
			}
			got, err := os.ReadFile("main.tf")
			if err != nil || !bytes.Equal(got, before) {
				t.Fatal("blocked migration modified configuration")
			}
			for _, name := range []string{"migration.tf", calls, filepath.Join(filepath.Dir(calls), ".fastly-tf-migrate")} {
				if _, err := os.Stat(name); !os.IsNotExist(err) {
					t.Fatalf("unexpected write to %s", name)
				}
			}
		})
	}
}
