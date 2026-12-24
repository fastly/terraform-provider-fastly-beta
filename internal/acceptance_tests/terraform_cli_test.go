package acceptancetests

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
)

type terraformCLI struct {
	t    *testing.T
	dir  string
	env  []string
	path string
}

// newTerraformCLI builds the provider, copies the named blocks/ directories
// into a temp dir, and returns a CLI rooted at the first one. Sibling
// directories land next to it so relative module sources resolve.
func newTerraformCLI(t *testing.T, rootDir string, siblings ...string) *terraformCLI {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}
	PreCheck(t)
	tfPath := os.Getenv("TF_ACC_TERRAFORM_PATH")
	if tfPath == "" {
		var err error
		tfPath, err = exec.LookPath("terraform")
		if err != nil {
			t.Fatalf("terraform CLI not found on PATH (set TF_ACC_TERRAFORM_PATH to override): %v", err)
		}
	}

	root := getRepoRoot()
	tmp := t.TempDir()
	binDir := t.TempDir()

	if out, err := runCmd(root, os.Environ(), "go", "build", "-o", filepath.Join(binDir, "terraform-provider-fastly-beta"), "."); err != nil {
		t.Fatalf("building provider: %v\n%s", err, out)
	}
	rc := filepath.Join(t.TempDir(), "dev.tfrc")
	rcBody := fmt.Sprintf("provider_installation {\n  dev_overrides {\n    \"fastly/fastly-beta\" = %q\n  }\n  direct {}\n}\n", binDir)
	if err := os.WriteFile(rc, []byte(rcBody), 0o600); err != nil {
		t.Fatal(err)
	}

	blocks := filepath.Join(root, "internal/acceptance_tests/blocks")
	for _, d := range append([]string{rootDir}, siblings...) {
		copyDir(t, filepath.Join(blocks, d), filepath.Join(tmp, d))
	}

	return &terraformCLI{
		t:    t,
		dir:  filepath.Join(tmp, rootDir),
		env:  append(cleanTerraformEnv(), "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "TF_INPUT=0"),
		path: tfPath,
	}
}

// cleanTerraformEnv drops variables that change terraform's behavior, state location or output
// (TF_LOG* lines would end up in the values read from `terraform output`) so runs behave the
// same on a developer machine and in CI.
func cleanTerraformEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "TF_CLI_ARGS" || strings.HasPrefix(name, "TF_CLI_ARGS_") || name == "TF_DATA_DIR" || name == "TF_WORKSPACE" ||
			name == "TF_LOG" || strings.HasPrefix(name, "TF_LOG_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func (c *terraformCLI) run(args ...string) (string, error) {
	return runCmd(c.dir, c.env, c.path, args...)
}

func (c *terraformCLI) must(args ...string) string {
	c.t.Helper()
	out, err := c.run(args...)
	if err != nil {
		c.t.Fatalf("terraform %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (c *terraformCLI) noChanges(varFile string) {
	c.t.Helper()
	if out, err := c.run("plan", "-detailed-exitcode", "-var-file="+varFile); err != nil {
		c.t.Fatalf("expected an empty plan: %v\n%s", err, out)
	}
}

// destroyOnCleanup destroys with whichever var-file *last returns, so a
// failure partway through still uses a file matching the applied state.
func (c *terraformCLI) destroyOnCleanup(prefix string, varFile *string) {
	c.t.Cleanup(func() {
		if out, err := c.run("destroy", "-auto-approve", "-var-file="+*varFile); err != nil {
			c.t.Errorf("destroy failed, services named %s-* may be dangling: %v\n%s", prefix, err, out)
		}
	})
}

func (c *terraformCLI) writeFile(name, body string) {
	c.t.Helper()
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		c.t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile(name, []byte(body), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

// Drives the real Terraform CLI because plugin-testing never installs local modules.
func TestAccFastlyServiceCDNAuto_module(t *testing.T) {
	cli := newTerraformCLI(t, "service_cdn_auto_module", "service_cdn_auto_module_child")

	prefix := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	suffix := acctest.RandString(10)
	writeVars := func(name string, backends ...[2]string) string {
		var b strings.Builder
		for _, be := range backends {
			fmt.Fprintf(&b, "  { name = %q, address = %q },\n", be[0], be[1])
		}
		tmpl, err := os.ReadFile(filepath.Join(cli.dir, "inputs.tfvars.tmpl"))
		if err != nil {
			t.Fatal(err)
		}
		cli.writeFile(name, strings.NewReplacer("{{.PREFIX}}", prefix, "{{.SUFFIX}}", suffix, "{{.BACKENDS}}", b.String()).Replace(string(tmpl)))
		return name
	}

	one := writeVars("one.tfvars", [2]string{"origin-1", "origin-1.example.com"})
	two := writeVars("two.tfvars", [2]string{"origin-1", "origin-1.example.com"}, [2]string{"origin-2", "origin-2.example.com"})

	cli.must("init")
	lastApplied := one
	cli.destroyOnCleanup(prefix, &lastApplied)
	cli.must("validate")
	cli.must("apply", "-auto-approve", "-var-file="+one)
	cli.noChanges(one)
	cli.must("apply", "-auto-approve", "-var-file="+two)
	lastApplied = two
	cli.noChanges(two)

	for _, o := range []string{"www_id", "api_id"} {
		if out := strings.TrimSpace(cli.must("output", "-raw", o)); out == "" {
			t.Errorf("output %s is empty", o)
		}
	}
}

// plugin-testing's state shim rejects for_each instances, so this runs the CLI.
// Keys are added and removed to exercise per-key instance addresses.
func TestAccFastlyServiceCDNAuto_forEach(t *testing.T) {
	cli := newTerraformCLI(t, "service_cdn_auto_for_each")

	prefix := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	dom := func() string { return fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10)) }
	writeVars := func(name string, domains map[string]string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "prefix = %q\ndomains = {\n", prefix)
		for k, v := range domains {
			fmt.Fprintf(&b, "  %q = %q\n", k, v)
		}
		b.WriteString("}\n")
		cli.writeFile(name, b.String())
		return name
	}
	a, b := dom(), dom()
	onlyA := writeVars("a.tfvars", map[string]string{"a": a})
	both := writeVars("ab.tfvars", map[string]string{"a": a, "b": b})
	onlyB := writeVars("b.tfvars", map[string]string{"b": b})

	cli.must("init")
	lastApplied := onlyA
	cli.destroyOnCleanup(prefix, &lastApplied)
	cli.must("validate")
	cli.must("apply", "-auto-approve", "-var-file="+onlyA)
	cli.noChanges(onlyA)
	cli.must("apply", "-auto-approve", "-var-file="+both)
	lastApplied = both
	cli.noChanges(both)
	cli.must("apply", "-auto-approve", "-var-file="+onlyB)
	lastApplied = onlyB
	cli.noChanges(onlyB)

	out := cli.must("output", "-json", "ids")
	if !strings.Contains(out, `"b"`) || strings.Contains(out, `"a"`) {
		t.Errorf("expected only key b in ids output, got %s", out)
	}
}

// A hand-written `import {}` block adopts a service that was dropped from state.
// The adoption must not bump the active version and must converge to an empty plan.
func TestAccFastlyServiceCDNAuto_importBlock(t *testing.T) {
	cli := newTerraformCLI(t, "service_cdn_auto_import_block")

	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	cli.writeFile("inputs.tfvars", fmt.Sprintf("name   = %q\ndomain = %q\n", name, fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))))
	vars := "inputs.tfvars"

	cli.must("init")
	var id string
	registerServiceFallbackCleanup(t, &id)
	cli.destroyOnCleanup(name, &vars)
	cli.must("apply", "-auto-approve", "-var-file="+vars)
	id = strings.TrimSpace(cli.must("output", "-raw", "id"))
	version := strings.TrimSpace(cli.must("output", "-raw", "active_version"))

	cli.must("state", "rm", "fastly_service_cdn_auto.www")
	cli.writeFile("import.tf", fmt.Sprintf("import {\n  to = fastly_service_cdn_auto.www\n  id = %q\n}\n", id))

	cli.must("apply", "-auto-approve", "-var-file="+vars)
	if got := strings.TrimSpace(cli.must("output", "-raw", "id")); got != id {
		t.Fatalf("imported service id = %s, want %s", got, id)
	}
	if got := strings.TrimSpace(cli.must("output", "-raw", "active_version")); got != version {
		t.Errorf("active_version after import = %s, want %s (import created a new version)", got, version)
	}
	cli.noChanges(vars)
}

// The import plan can't be empty for Compute because package.filename is local-only, but
// applying it must not re-upload the package or create a new version.
func TestAccFastlyServiceComputeAuto_importBlock(t *testing.T) {
	cli := newTerraformCLI(t, "service_compute_auto_import_block")

	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	cli.writeFile("inputs.tfvars", fmt.Sprintf("name         = %q\ndomain       = %q\npackage_path = %q\n", name, fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10)), GetPackagePath()))
	vars := "inputs.tfvars"

	cli.must("init")
	var id string
	registerServiceFallbackCleanup(t, &id)
	cli.destroyOnCleanup(name, &vars)
	cli.must("apply", "-auto-approve", "-var-file="+vars)
	id = strings.TrimSpace(cli.must("output", "-raw", "id"))
	version := strings.TrimSpace(cli.must("output", "-raw", "active_version"))

	cli.must("state", "rm", "fastly_service_compute_auto.www")
	cli.writeFile("import.tf", fmt.Sprintf("import {\n  to = fastly_service_compute_auto.www\n  id = %q\n}\n", id))

	cli.must("apply", "-auto-approve", "-var-file="+vars)
	if got := strings.TrimSpace(cli.must("output", "-raw", "active_version")); got != version {
		t.Errorf("active_version after import = %s, want %s (import re-uploaded the package and created a new version)", got, version)
	}
	cli.noChanges(vars)
}

func runCmd(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		err = fmt.Errorf("exit status %d", ee.ExitCode())
	}
	return buf.String(), err
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
}
