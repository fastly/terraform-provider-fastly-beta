package migrate

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func backendIAMFixture(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "backend_iam", "full", file))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPlanBackendIAMGolden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := backendIAMFixture(t, "legacy.tf")
	want := backendIAMFixture(t, "expected.tf")
	writeConfig(t, dir, "main.tf", source)

	plan := newPlan(t, dir)
	if plan.Blocked() || len(plan.Moves) != 1 || len(plan.Changes) != 2 {
		t.Fatalf("unexpected plan: moves=%v issues=%v findings=%v", plan.Moves, plan.Issues, plan.Analysis.Findings)
	}
	if changedFile(t, plan, "main.tf") != want {
		// No raw HCL in test failure: the fixture contains a sensitive external ID.
		t.Fatal("backend IAM migration golden mismatch")
	}
	for _, render := range []func(io.Writer, Result) error{WriteText, WriteApplyPreview} {
		var out bytes.Buffer
		if err := render(&out, plan); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "SYNTHETIC_EXTERNAL_ID") ||
			strings.Contains(out.String(), "+++ b/") || !strings.Contains(out.String(), "HCL diff withheld") {
			t.Fatal("backend IAM preview exposed the external ID or lacked the safety notice")
		}
	}
	requireStableAfterApply(t, dir, plan)
	applied, err := os.ReadFile(filepath.Join(dir, "main.tf"))
	if err != nil || string(applied) != want {
		t.Fatal("write did not match independent golden HCL")
	}
}

func TestPlanBackendIAMRejectsUnsafeShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body, want string }{
		{"unsupported vendor", `iam_vendor = "gcp"`, `"iam_vendor" cannot be safely migrated`},
		{"empty vendor", `iam_vendor = ""`, `"iam_vendor" cannot be safely migrated`},
		{"empty region", "iam_vendor = \"aws\"\n    iam_region = \"\"", `"iam_region" cannot be safely migrated`},
		{"role without vendor", `iam_role = "SYNTHETIC_ROLE"`, `"iam_role" cannot be safely migrated`},
		{"region without vendor", `iam_region = "us-east-1"`, `"iam_region" cannot be safely migrated`},
		{"null vendor", "iam_vendor = null\n    iam_product = \"s3\"", `"iam_product" cannot be safely migrated`},
		{"external ID without role", "iam_vendor = \"aws\"\n    iam_external_id = \"SYNTHETIC_EXTERNAL_ID\"", `"iam_external_id" cannot be safely migrated`},
		{"target authentication", "iam_vendor = \"aws\"\n    authentication = { iam_role = \"SYNTHETIC_ROLE\" }", `"authentication" cannot be safely migrated`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := "resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n  backend {\n    name = \"origin\"\n    address = \"example.com\"\n    " + tc.body + "\n  }\n}\n"
			writeConfig(t, dir, "main.tf", source)
			plan := newPlan(t, dir)
			if !plan.Blocked() || len(plan.Changes) != 0 || len(plan.Moves) != 0 {
				t.Fatal("migration accepted an IAM shape the target provider rejects")
			}
			var out bytes.Buffer
			if err := WriteText(&out, plan); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "SYNTHETIC_") || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("finding exposed an IAM value or missed %q", tc.want)
			}
		})
	}
}

func TestPlanBackendIAMAllowsUnknownExpressions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"unknown vendor", "iam_vendor = var.vendor\n    iam_region = \"us-east-1\""},
		{"unknown role", "iam_vendor = \"aws\"\n    iam_role = var.role\n    iam_external_id = var.external_id"},
		{"vendor only", `iam_vendor = "aws"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := "resource \"fastly_service_vcl\" \"demo\" {\n  name = \"demo\"\n  backend {\n    name = \"origin\"\n    address = \"example.com\"\n    " + tc.body + "\n  }\n}\n"
			writeConfig(t, dir, "main.tf", source)
			plan := newPlan(t, dir)
			if plan.Blocked() || len(plan.Moves) != 1 {
				t.Fatalf("migration blocked: issues=%v findings=%v", plan.Issues, plan.Analysis.Findings)
			}
		})
	}
}
