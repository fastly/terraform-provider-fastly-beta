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

// Drives the real Terraform CLI because plugin-testing never installs local modules.
func TestAccFastlyServiceCDNAuto_module(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}
	PreCheck(t)
	tfPath, err := exec.LookPath("terraform")
	if err != nil {
		t.Fatalf("terraform CLI not found on PATH: %v", err)
	}

	root := getRepoRoot()
	tmp := t.TempDir()
	work := filepath.Join(tmp, "module_cdn_auto")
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
	copyDir(t, filepath.Join(blocks, "module_cdn_auto"), work)
	copyDir(t, filepath.Join(blocks, "module_cdn_auto_service"), filepath.Join(tmp, "module_cdn_auto_service"))

	env := append(os.Environ(), "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "TF_INPUT=0")
	tf := func(args ...string) (string, error) { return runCmd(work, env, tfPath, args...) }
	mustTF := func(args ...string) string {
		t.Helper()
		out, err := tf(args...)
		if err != nil {
			t.Fatalf("terraform %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	noChanges := func(varFile string) {
		t.Helper()
		out, err := tf("plan", "-detailed-exitcode", "-var-file="+varFile)
		if err != nil {
			t.Fatalf("expected an empty plan: %v\n%s", err, out)
		}
	}

	workRoot, err := os.OpenRoot(work)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workRoot.Close() })

	prefix := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	suffix := acctest.RandString(10)
	writeVars := func(name string, backends ...[2]string) string {
		var b strings.Builder
		for _, be := range backends {
			fmt.Fprintf(&b, "  { name = %q, address = %q },\n", be[0], be[1])
		}
		tmpl, err := os.ReadFile(filepath.Join(work, "inputs.tfvars.tmpl"))
		if err != nil {
			t.Fatal(err)
		}
		body := strings.NewReplacer("{{.PREFIX}}", prefix, "{{.SUFFIX}}", suffix, "{{.BACKENDS}}", b.String()).Replace(string(tmpl))
		if err := workRoot.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}

	one := writeVars("one.tfvars", [2]string{"origin-1", "origin-1.example.com"})
	two := writeVars("two.tfvars", [2]string{"origin-1", "origin-1.example.com"}, [2]string{"origin-2", "origin-2.example.com"})

	mustTF("init")
	lastApplied := one
	t.Cleanup(func() {
		if out, err := tf("destroy", "-auto-approve", "-var-file="+lastApplied); err != nil {
			t.Errorf("destroy failed, services named %s-* may be dangling: %v\n%s", prefix, err, out)
		}
	})
	mustTF("validate")
	mustTF("apply", "-auto-approve", "-var-file="+one)
	noChanges(one)
	mustTF("apply", "-auto-approve", "-var-file="+two)
	lastApplied = two
	noChanges(two)

	for _, o := range []string{"www_id", "api_id"} {
		if out := strings.TrimSpace(mustTF("output", "-raw", o)); out == "" {
			t.Errorf("output %s is empty", o)
		}
	}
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
