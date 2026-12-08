package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	migrationmigrate "github.com/fastly/terraform-provider-fastly-beta/internal/migration/migrate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/testutil"
)

// privateBackupDir makes backup root permissions explicit. Test temporary
// directory permissions can vary across Go versions and host umasks; real
// migrations must still reject an existing group/world-accessible directory.
func privateBackupDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("make backup directory private: %v", err)
	}
	return dir
}

func TestMigrateDryRunCommandEndToEndDoesNotWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	before := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, before); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	command := NewCommand(Config{Writer: &stdout, ErrWriter: &stderr})
	if err := command.Run(context.Background(),
		[]string{commandName, "migrate", "--dry-run", dir}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"Migration dry-run: READY", "fastly_service_vcl.demo",
		"fastly_service_cdn_auto.demo", "+++ b/migration.tf", "Files to change: 2",
	} {
		if !strings.Contains(stdout.String(), text) {
			t.Fatalf("preview missing %q:\n%s", text, stdout.String())
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, before) {
		t.Fatal("dry-run modified Terraform config")
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created Terraform file: %v", err)
	}
	if got := stderr.String(); got != "" {
		t.Fatalf("unexpected stderr: %s", got)
	}
}

func TestMigrateDryRunReturnsBlockerExitCodeWithoutPartialDiff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	input := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
  product_enablement {
    domain_inspector = var.enabled
  }
}
`)
	if err := writeConfigFile(filepath.Join(dir, "main.tf"), input); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	command := NewCommand(Config{Writer: &stdout, ErrWriter: io.Discard})
	err := command.Run(context.Background(), []string{commandName, "migrate", "--dry-run", dir})
	var coder interface{ ExitCode() int }
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeAnalysisBlocked {
		t.Fatalf("blocked exit = %v, want %d", err, exitCodeAnalysisBlocked)
	}
	if !strings.Contains(stdout.String(), "Migration dry-run: BLOCKED") ||
		!strings.Contains(stdout.String(), "No changes proposed") ||
		strings.Contains(stdout.String(), "--- a/main.tf") {
		t.Fatalf("blocked command leaked partial diff:\n%s", stdout.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, input) {
		t.Fatal("blocked command wrote source")
	}
}

func TestMigrateRequiresExplicitModeAndRejectsExtraArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{commandName, "migrate"},
		{commandName, "migrate", "somewhere"},
		{commandName, "migrate", "--dry-run", "one", "two"},
	} {
		var called bool
		command := NewCommand(Config{
			Writer: io.Discard, ErrWriter: io.Discard,
			MigrateDryRun: func(context.Context, string) (migrationmigrate.Result, error) {
				called = true
				return migrationmigrate.Result{}, nil
			},
		})
		err := command.Run(context.Background(), args)
		var coder interface{ ExitCode() int }
		if !errors.As(err, &coder) || coder.ExitCode() != exitCodeUsage {
			t.Errorf("args=%q: exit=%v, want usage error", args, err)
		}
		if called {
			t.Fatalf("invalid args %q invoked preview", args)
		}
	}
}

func TestMigrateDryRunUsesDefaultAndSelectedPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{commandName, "migrate", "--dry-run"}, "."},
		{[]string{commandName, "migrate", "--dry-run", "./project"}, "./project"},
	} {
		var got string
		command := NewCommand(Config{
			Writer: io.Discard, ErrWriter: io.Discard,
			MigrateDryRun: func(_ context.Context, path string) (migrationmigrate.Result, error) {
				got = path
				return migrationmigrate.Result{}, nil
			},
		})
		if err := command.Run(context.Background(), tc.args); err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("args=%q: got path %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestMigrateDryRunReturnsExecutionAndOutputErrors(t *testing.T) {
	t.Parallel()
	command := NewCommand(Config{
		Writer: io.Discard, ErrWriter: io.Discard,
		MigrateDryRun: func(context.Context, string) (migrationmigrate.Result, error) {
			return migrationmigrate.Result{}, errors.New("planning failed")
		},
	})
	err := command.Run(context.Background(), []string{commandName, "migrate", "--dry-run"})
	var coder interface{ ExitCode() int }
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeFailure {
		t.Fatalf("planning failure: got %v", err)
	}

	command = NewCommand(Config{
		Writer: failingWriter{}, ErrWriter: io.Discard,
		MigrateDryRun: func(context.Context, string) (migrationmigrate.Result, error) {
			return migrationmigrate.Result{}, nil
		},
	})
	err = command.Run(context.Background(), []string{commandName, "migrate", "--dry-run"})
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeFailure {
		t.Fatalf("output failure: got %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("output unavailable")
}

func TestMigrateDryRunUsesRuntimeWriter(t *testing.T) {
	t.Parallel()
	var configured, runtime bytes.Buffer
	command := NewCommand(Config{
		Writer: &configured, ErrWriter: io.Discard,
		MigrateDryRun: func(context.Context, string) (migrationmigrate.Result, error) {
			return migrationmigrate.Result{}, nil
		},
	})
	migrate := findSubcommand(t, command, "migrate")
	migrate.Writer = &runtime
	if err := migrate.Run(context.Background(), []string{"migrate", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runtime.String(), "Migration dry-run: READY") || configured.Len() != 0 {
		t.Fatalf("runtime writer not used, runtime=%q configured=%q", runtime.String(), configured.String())
	}
}

func TestMigrateWriteEndToEndAndNoOpRerun(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	before := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, before); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := NewCommand(Config{Writer: &stdout, ErrWriter: &stderr})
	args := []string{commandName, "migrate", "--write", "--backup-dir", backups, dir}
	if err := cmd.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{
		"Migration write: READY", "Resources to move: 1", "Files to change: 2",
		"Migration complete: 2 file(s) written.", "Recovery backups:",
	} {
		if !strings.Contains(stdout.String(), wanted) {
			t.Fatalf("write result missing %q:\n%s", wanted, stdout.String())
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(after, []byte("fastly_service_cdn_auto")) ||
		bytes.Contains(after, []byte(`resource "fastly_service_vcl"`)) {
		t.Fatalf("expected migrated HCL: %s", after)
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "Migration write: READY") || stderr.Len() != 0 {
		t.Fatalf("unexpected output stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	stdout.Reset()
	// A second CLI invocation uses a fresh command, as in the real binary.
	cmd = NewCommand(Config{Writer: &stdout, ErrWriter: &stderr})
	if err := cmd.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "Migration complete: no changes necessary.") ||
		strings.Contains(stdout.String(), "Recovery backups:") {
		t.Fatalf("second run not a no-op: %s", stdout.String())
	}
}

func TestMigrateWriteUpgradesProviderRequirementsAndConfiguration(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	before := []byte(`terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 9.0"
    }
  }
}
provider "fastly" {
  alias = "edge"
  api_key = var.legacy_key
  base_url = "https://api.fastly.com"
}
resource "fastly_service_vcl" "demo" {
  provider = fastly.edge
  name = "demo"
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, before); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := NewCommand(Config{Writer: &out, ErrWriter: io.Discard})
	if err := cmd.Run(context.Background(),
		[]string{commandName, "migrate", "--write", "--backup-dir", backups, dir}); err != nil {
		t.Fatalf("write failed: %v\n%s", err, out.String())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`source  = "fastly/fastly"`,
		`version = ">= 20.0.0"`,
		`api_token = var.legacy_key`,
		`api_endpoint = "https://api.fastly.com"`,
		`provider = fastly.edge`,
		`resource "fastly_service_cdn_auto"`,
	} {
		if !bytes.Contains(after, []byte(expected)) {
			t.Errorf("missing %q in written configuration:\n%s", expected, after)
		}
	}
	if bytes.Contains(after, []byte(`version = "~> 9.0"`)) ||
		bytes.Contains(after, []byte(`api_key =`)) {
		t.Fatalf("legacy provider settings remain:\n%s", after)
	}
	// The original lockfile is a read-only source prerequisite, never a
	// target-version rewrite or a Terraform installation operation.
	lock, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(lock, []byte(`version = "9.1.0"`)) {
		t.Fatalf("legacy lockfile modified: %s", lock)
	}
	if !strings.Contains(out.String(), "Migration complete:") {
		t.Fatalf("missing success report: %s", out.String())
	}
}

func TestMigrateProductImportDryRunAndWrite(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	before := []byte(`terraform {
  required_providers {
    fastly = {
      source = "fastly/fastly"
      version = "~> 9.0"
    }
  }
}
provider "fastly" {}
resource "fastly_service_vcl" "demo_service" {
  name = "demo"
  product_enablement {
    domain_inspector = true
    websockets = false
  }
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, before); err != nil {
		t.Fatal(err)
	}
	lockBefore, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd := NewCommand(Config{Writer: &output, ErrWriter: io.Discard})
	if err := cmd.Run(context.Background(), []string{commandName, "migrate", "--dry-run", dir}); err != nil {
		t.Fatalf("dry-run failed: %v, output: %s", err, output.String())
	}
	for _, expected := range []string{`fastly_service_product_domain_inspector`, `fastly_service_product_websockets`, `import {`, `moved {`} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("missing dry-run diff fragment %q", expected)
		}
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, before) {
		t.Fatal("dry-run changed main.tf")
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote migration.tf: %v", err)
	}
	output.Reset()
	cmd = NewCommand(Config{Writer: &output, ErrWriter: io.Discard})
	if err := cmd.Run(context.Background(), []string{commandName, "migrate", "--write", "--backup-dir", backups, dir}); err != nil {
		t.Fatalf("write failed: %v, output: %s", err, output.String())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(after, []byte("product_enablement")) ||
		!bytes.Contains(after, []byte(`resource "fastly_service_cdn_auto"`)) {
		t.Fatalf("invalid rewritten service: %s", after)
	}
	generated, err := os.ReadFile(filepath.Join(dir, "migration.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(generated, []byte("import {")) != 2 ||
		!bytes.Contains(generated, []byte(`enabled    = false`)) ||
		!bytes.Contains(generated, []byte(`id = fastly_service_cdn_auto.demo_service.id`)) {
		t.Fatalf("expected both products imported, with disabled state preserved: %s", generated)
	}
	lockAfter, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	if err != nil || !bytes.Equal(lockAfter, lockBefore) {
		t.Fatal("CLI changed legacy provider lockfile")
	}

	output.Reset()
	cmd = NewCommand(Config{Writer: &output, ErrWriter: io.Discard})
	if err := cmd.Run(context.Background(), []string{commandName, "migrate", "--write", "--backup-dir", backups, dir}); err != nil {
		t.Fatalf("second write failed: %v", err)
	}
	if !strings.Contains(output.String(), "Migration complete: no changes necessary.") {
		t.Fatalf("second write not idempotent: %s", output.String())
	}
}

func TestMigrateWriteBlockedNeverCreatesBackupOrWrites(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	input := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
  product_enablement {
    domain_inspector = var.enabled
  }
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, input); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	cmd := NewCommand(Config{Writer: &stdout, ErrWriter: io.Discard})
	err := cmd.Run(context.Background(), []string{commandName, "migrate", "--write", "--backup-dir", backups, dir})
	var coder interface{ ExitCode() int }
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeAnalysisBlocked {
		t.Fatalf("blocked migration exit=%v", err)
	}
	if strings.Contains(stdout.String(), "--- a/main.tf") ||
		!strings.Contains(stdout.String(), "Migration write: BLOCKED") {
		t.Fatalf("blocked migration leaked partial diff: %s", stdout.String())
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, input) {
		t.Fatal("blocked migration wrote Terraform files")
	}
	if _, err := os.Stat(filepath.Join(backups, "backups")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("blocked migration initialized backup storage")
	}
}

func TestMigrateWritePreviewOutputFailureDoesNotWrite(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	input := []byte("resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n}\n")
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, input); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(Config{Writer: failingWriter{}, ErrWriter: io.Discard})
	err := cmd.Run(context.Background(), []string{commandName, "migrate", "--write", "--backup-dir", backups, dir})
	var coder interface{ ExitCode() int }
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeFailure {
		t.Fatalf("stdout failure = %v", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(got, input) {
		t.Fatal("failed output mutated source")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "migration.tf")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("failed output wrote new migration file")
	}
	if _, statErr := os.Stat(filepath.Join(backups, "backups")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("failed output created backup storage")
	}
}

func TestMigrateFlagConflicts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, []byte("resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n}\n")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"dry-run succeeds even when changes are needed", []string{commandName, "migrate", "--dry-run", dir}, 0},
		{"conflicting modes", []string{commandName, "migrate", "--dry-run", "--write", dir}, exitCodeUsage},
		{"backup with dry-run", []string{commandName, "migrate", "--dry-run", "--backup-dir", t.TempDir(), dir}, exitCodeUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := NewCommand(Config{Writer: io.Discard, ErrWriter: io.Discard})
			err := cmd.Run(context.Background(), tc.args)
			if tc.code == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var coder interface{ ExitCode() int }
			if !errors.As(err, &coder) || coder.ExitCode() != tc.code {
				t.Fatalf("exit=%v want=%d", err, tc.code)
			}
		})
	}
}

// countingOutputWriter ensures write mode emits preview chunks rather than
// accumulating a second in-memory copy of the full diff.
func TestMigrateDoesNotExposeCheckFlag(t *testing.T) {
	t.Parallel()
	var called bool
	cmd := NewCommand(Config{
		Writer: io.Discard, ErrWriter: io.Discard,
		MigrateDryRun: func(context.Context, string) (migrationmigrate.Result, error) {
			called = true
			return migrationmigrate.Result{}, nil
		},
	})
	err := cmd.Run(context.Background(), []string{commandName, "migrate", "--dry-run", "--check"})
	if err == nil || called {
		t.Fatalf("removed --check flag accepted: err=%v planner called=%t", err, called)
	}
}

type countingOutputWriter struct {
	bytes.Buffer
	writes int
}

func (w *countingOutputWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.Buffer.Write(p)
}

func TestMigrateWriteStreamsPreviewBeforeApply(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	before := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
}
`)
	if err := writeConfigFile(filepath.Join(dir, "main.tf"), before); err != nil {
		t.Fatal(err)
	}
	writer := &countingOutputWriter{}
	cmd := NewCommand(Config{Writer: writer, ErrWriter: io.Discard})
	if err := cmd.Run(context.Background(),
		[]string{commandName, "migrate", "--write", "--backup-dir", backups, dir}); err != nil {
		t.Fatal(err)
	}
	if writer.writes < 3 {
		t.Fatalf("preview was not streamed: %d writes", writer.writes)
	}
	if !strings.Contains(writer.String(), "Migration complete: 2 file(s) written.") {
		t.Fatalf("missing completion report: %s", writer.String())
	}
}

type shortOutputWriter struct{}

func (shortOutputWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	return len(data) / 2, nil
}

func TestMigrateWriteRejectsShortPreviewOutputWithoutWriting(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	path := filepath.Join(dir, "main.tf")
	before := []byte("resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n}\n")
	if err := writeConfigFile(path, before); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(Config{Writer: shortOutputWriter{}, ErrWriter: io.Discard})
	err := cmd.Run(context.Background(),
		[]string{commandName, "migrate", "--write", "--backup-dir", backups, dir})
	var coder interface{ ExitCode() int }
	if !errors.As(err, &coder) || coder.ExitCode() != exitCodeFailure {
		t.Fatalf("short preview output returned %v, want exit code %d", err, exitCodeFailure)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(got, before) {
		t.Fatal("short preview output modified Terraform")
	}
	if _, statErr := os.Stat(filepath.Join(backups, "backups")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("short preview output initialized backups")
	}
}

func writeConfigFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	if err := root.WriteFile(filepath.Base(path), data, 0o600); err != nil {
		return err
	}
	return testutil.SeedLegacyLockfile(dir)
}

func TestMigrateWriteBlockedByMissingLegacyLockfileWritesNothing(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	path := filepath.Join(dir, "main.tf")
	before := []byte("resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n}\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--dry-run", "--write"} {
		args := []string{commandName, "migrate", mode}
		if mode == "--write" {
			args = append(args, "--backup-dir", backups)
		}
		var stdout, stderr bytes.Buffer
		err := NewCommand(Config{Writer: &stdout, ErrWriter: &stderr}).Run(context.Background(), append(args, dir))
		var exit exitError
		if !errors.As(err, &exit) || exit.code != exitCodeAnalysisBlocked {
			t.Fatalf("%s error = %v, want exit code %d", mode, err, exitCodeAnalysisBlocked)
		}
		if !strings.Contains(stdout.String(), ".terraform.lock.hcl is missing") {
			t.Fatalf("%s output missing prerequisite diagnostic:\n%s", mode, stdout.String())
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("configuration changed: %v\n%s", err, after)
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("migration.tf created: %v", err)
	}
}

// CDN FOS is supported by the 10.3.0 provider; a previous regression test
// expected it to remain blocked. Compute FOS is still a separate manual gate.
func TestMigrateVCLFOSIsSupported(t *testing.T) {
	t.Parallel()

	dir, backups := t.TempDir(), privateBackupDir(t)
	input := []byte(`resource "fastly_service_vcl" "demo" {
  name = "demo"
  logging_fos {
    name        = "fos"
    bucket_name = "test-owned-bucket"
    region      = "us-east"
  }
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, input); err != nil {
		t.Fatal(err)
	}
	lock := []byte(`provider "registry.terraform.io/fastly/fastly" {
  version = "10.3.0"
}
`)
	if err := os.WriteFile(filepath.Join(dir, ".terraform.lock.hcl"), lock, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"--dry-run", "--write"} {
		args := []string{commandName, "migrate", mode}
		if mode == "--write" {
			args = append(args, "--backup-dir", backups)
		}
		var output, stderr bytes.Buffer
		if err := NewCommand(Config{Writer: &output, ErrWriter: &stderr}).Run(
			context.Background(), append(args, dir)); err != nil {
			t.Fatalf("%s: supported CDN FOS was blocked: %v; output: %s; stderr: %s",
				mode, err, output.String(), stderr.String())
		}
		if !strings.Contains(output.String(), "READY") ||
			!strings.Contains(output.String(), "fastly_service_cdn_auto.demo") {
			t.Fatalf("%s: missing supported VCL FOS migration: %s", mode, output.String())
		}
		if mode == "--dry-run" {
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, input) {
				t.Fatal("CDN FOS dry-run modified source")
			}
			if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("CDN FOS dry-run created migration.tf")
			}
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(got, []byte(`resource "fastly_service_cdn_auto" "demo"`)) ||
		!bytes.Contains(got, []byte(`logging_fos {`)) ||
		!bytes.Contains(got, []byte(`format = `)) {
		t.Fatal("CDN FOS write did not preserve the endpoint and pin its legacy format")
	}
	moved, err := os.ReadFile(filepath.Join(dir, "migration.tf"))
	if err != nil ||
		!bytes.Contains(moved, []byte("from = fastly_service_vcl.demo")) ||
		!bytes.Contains(moved, []byte("to   = fastly_service_cdn_auto.demo")) {
		t.Fatal("CDN FOS write did not generate the expected moved block")
	}
}

func TestMigrateNewLegacySchemaConfigurationRemainsBlocked(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, resource, block, finding string
	}{
		{
			name: "Compute FOS", resource: "fastly_service_compute",
			block: `logging_fos {
    name = "fos"
    bucket_name = "example"
    region = "us-east"
  }`,
			finding: "fastly_service_compute.logging_fos is blocked",
		},
	}
	for _, attribute := range []string{"iam_vendor", "iam_product", "iam_region", "iam_role", "iam_external_id"} {
		cases = append(cases, struct {
			name, resource, block, finding string
		}{
			name: attribute, resource: "fastly_service_vcl",
			block: `backend {
    name = "origin"
    address = "example.com"
    ` + attribute + ` = "synthetic-iam-value"
  }`,
			// Alone, each value fails target validation: a vendor other than aws, or a
			// dependent field without a vendor.
			finding: `Legacy backend option "` + attribute + `" cannot be safely migrated.`,
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, backups := t.TempDir(), privateBackupDir(t)
			input := []byte("resource \"" + tc.resource + "\" \"demo\" {\n  name = \"demo\"\n  " + tc.block + "\n}\n")
			path := filepath.Join(dir, "main.tf")
			if err := writeConfigFile(path, input); err != nil {
				t.Fatal(err)
			}
			// Ensure the configured production release passes version preflight;
			// it is the unsupported configuration, not a missing lockfile, that blocks.
			lock := []byte("provider \"registry.terraform.io/fastly/fastly\" {\n  version = \"10.3.0\"\n}\n")
			if err := os.WriteFile(filepath.Join(dir, ".terraform.lock.hcl"), lock, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"--dry-run", "--write"} {
				args := []string{commandName, "migrate", mode}
				if mode == "--write" {
					args = append(args, "--backup-dir", backups)
				}
				var stdout bytes.Buffer
				err := NewCommand(Config{Writer: &stdout, ErrWriter: io.Discard}).Run(context.Background(), append(args, dir))
				var coder interface{ ExitCode() int }
				if !errors.As(err, &coder) || coder.ExitCode() != exitCodeAnalysisBlocked {
					t.Fatalf("%s: expected blocked exit, got %v", mode, err)
				}
				if !strings.Contains(stdout.String(), tc.finding) {
					t.Fatalf("%s: missing configuration blocker %q: %s", mode, tc.finding, stdout.String())
				}
				if strings.Contains(stdout.String(), "synthetic-iam-value") ||
					strings.Contains(stdout.String(), "--- a/main.tf") {
					t.Fatal("blocked migration exposed an IAM setting or partial diff")
				}
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, input) {
				t.Fatal("blocked migration changed original HCL")
			}
			got, err = os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
			if err != nil || !bytes.Equal(got, lock) {
				t.Fatal("blocked migration changed the source lockfile")
			}
			if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("blocked migration created migration.tf")
			}
			if _, err := os.Stat(filepath.Join(backups, "backups")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("blocked migration created backup storage")
			}
		})
	}
}

func TestMigrateReferenceRewriteTransaction(t *testing.T) {
	t.Parallel()
	for _, blocked := range []bool{false, true} {
		name := "supported"
		if blocked {
			name = "unsupported"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, backups := t.TempDir(), privateBackupDir(t)
			service := []byte("resource \"fastly_service_compute\" \"demo\" {\n  name = \"demo\"\n  package { filename = \"pkg.tar.gz\" }\n}\n")
			refs := []byte("output \"id\" { value = fastly_service_compute.demo.id }\n")
			if blocked {
				refs = append(refs, []byte("output \"old\" { value = fastly_service_compute.demo.cloned_version }\n")...)
			}
			main, output := filepath.Join(dir, "main.tf"), filepath.Join(dir, "outputs.tf")
			if err := writeConfigFile(main, service); err != nil {
				t.Fatal(err)
			}
			if err := writeConfigFile(output, refs); err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(dir, ".terraform.lock.hcl")
			lockBefore, err := os.ReadFile(lock)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"--dry-run", "--write"} {
				var stdout bytes.Buffer
				command := NewCommand(Config{Writer: &stdout, ErrWriter: io.Discard})
				args := []string{commandName, "migrate", mode}
				if mode == "--write" {
					args = append(args, "--backup-dir", backups)
				}
				err := command.Run(context.Background(), append(args, dir))
				if blocked {
					var code interface{ ExitCode() int }
					if !errors.As(err, &code) || code.ExitCode() != exitCodeAnalysisBlocked ||
						!strings.Contains(stdout.String(), "cloned_version") ||
						!strings.Contains(stdout.String(), "No changes proposed") {
						t.Fatalf("%s not safely blocked: %v\n%s", mode, err, stdout.String())
					}
				} else if err != nil || !strings.Contains(stdout.String(), "fastly_service_compute_auto.demo.id") {
					t.Fatalf("%s failed: %v\n%s", mode, err, stdout.String())
				}
				if blocked || mode == "--dry-run" {
					got, err := os.ReadFile(output)
					if err != nil || !bytes.Equal(got, refs) {
						t.Fatal("preflight changed reference file")
					}
					got, err = os.ReadFile(main)
					if err != nil || !bytes.Equal(got, service) {
						t.Fatal("preflight changed service file")
					}
					if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
						t.Fatal("preflight generated migration.tf")
					}
				}
			}
			lockAfter, err := os.ReadFile(lock)
			if err != nil || !bytes.Equal(lockBefore, lockAfter) {
				t.Fatal("migration changed provider lockfile")
			}
			if !blocked {
				got, err := os.ReadFile(output)
				if err != nil || !bytes.Equal(got, bytes.ReplaceAll(refs, []byte("fastly_service_compute."), []byte("fastly_service_compute_auto."))) {
					t.Fatalf("write did not rewrite output: %v %s", err, got)
				}
			}
		})
	}
}

func TestMigrateSnippetOwnershipBlockedBeforeWrite(t *testing.T) {
	t.Parallel()
	dir, backups := t.TempDir(), privateBackupDir(t)
	input := []byte(`resource "fastly_service_vcl" "demo" {
  name = "migration"
  dynamicsnippet {
    name    = "header"
    type    = "recv"
    content = "private-inline-body"
  }
}
resource "fastly_service_dynamic_snippet_content" "writer" {
  service_id = fastly_service_vcl.demo.id
  snippet_id = var.snippet_id
  content    = "private-external-body"
}
`)
	path := filepath.Join(dir, "main.tf")
	if err := writeConfigFile(path, input); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{commandName, "migrate", "--dry-run", dir},
		{commandName, "migrate", "--write", "--backup-dir", backups, dir},
	} {
		var out bytes.Buffer
		err := NewCommand(Config{Writer: &out, ErrWriter: &out}).Run(context.Background(), args)
		var coder interface{ ExitCode() int }
		if !errors.As(err, &coder) || coder.ExitCode() != exitCodeAnalysisBlocked ||
			!strings.Contains(out.String(), "BLOCKED") || strings.Contains(out.String(), "private-") {
			t.Fatalf("unexpected blocked response for %v: %v", args, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, input) {
		t.Fatal("blocked migration modified source")
	}
	if _, err := os.Stat(filepath.Join(dir, "migration.tf")); !os.IsNotExist(err) {
		t.Fatalf("unexpected migration.tf: %v", err)
	}
	if entries, err := os.ReadDir(backups); err != nil || len(entries) != 0 {
		t.Fatal("blocked migration created a backup")
	}
}
