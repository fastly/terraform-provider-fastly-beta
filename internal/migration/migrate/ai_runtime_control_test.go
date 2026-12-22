package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func aiRuntimeControlFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ai_runtime_control", filepath.FromSlash(path))) // #nosec G304 -- test fixtures
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPlanAIRuntimeControlGolden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, file := range []string{"main.tf", "outputs.tf", ".terraform.lock.hcl"} {
		writeConfig(t, dir, file, string(aiRuntimeControlFixture(t, "before/"+file)))
	}

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("preview blocked: %#v (preflight: %#v)", result.Issues, result.Analysis.Findings)
	}
	if len(result.Moves) != 0 {
		t.Fatalf("moves = %#v, want none: the resources keep their type names", result.Moves)
	}
	paths := make([]string, 0, len(result.Changes))
	for _, change := range result.Changes {
		paths = append(paths, change.Path)
		if want := aiRuntimeControlFixture(t, "after/"+change.Path); !bytes.Equal(change.After, want) {
			t.Fatalf("unexpected %s after:\n%s\nwant:\n%s", change.Path, change.After, want)
		}
	}
	if strings.Join(paths, ",") != "main.tf,outputs.tf" {
		t.Fatalf("changed files = %v", paths)
	}
	requireTargetSchemaShape(t, string(aiRuntimeControlFixture(t, "after/main.tf")))
	requireStableAfterApply(t, dir, result)
}

func TestPlanAIRuntimeControlBlocksUnsupportedConfiguration(t *testing.T) {
	t.Parallel()
	const key = `resource "fastly_ai_runtime_control_virtual_key" "app" {
  name          = "app"
  provider_name = "Anthropic"
  rpm_limit     = 60
}
`
	tests := map[string]struct {
		source string
		want   string
	}{
		"model reference": {
			source: key + `
output "model" {
  value = fastly_ai_runtime_control_virtual_key.app.model
}
`,
			want: "model",
		},
		"rate limit reference": {
			source: key + `
output "rpm" {
  value = fastly_ai_runtime_control_virtual_key.app.rpm_limit
}
`,
			want: "rpm_limit",
		},
		"data source model filter": {
			source: `data "fastly_ai_runtime_control_virtual_keys" "claude" {
  model = "claude-sonnet-4-20250514"
}
`,
			want: "filters by model",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", tt.source)

			result := newPlan(t, dir)
			if !result.Blocked() {
				t.Fatalf("preview was not blocked; changes: %#v", result.Changes)
			}
			var messages []string
			for _, issue := range result.Issues {
				messages = append(messages, issue.Message)
			}
			for _, finding := range result.Analysis.Findings {
				messages = append(messages, finding.Message)
			}
			if joined := strings.Join(messages, "\n"); !strings.Contains(joined, tt.want) {
				t.Fatalf("diagnostics do not mention %q:\n%s", tt.want, joined)
			}
		})
	}
}

func TestPlanAIRuntimeControlIAMProviderConnections(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, ".terraform.lock.hcl", `provider "registry.terraform.io/fastly/fastly" {
  version     = "10.6.0"
  constraints = ">= 10.6.0"
}
`)
	writeConfig(t, dir, "main.tf", `resource "fastly_ai_runtime_control_provider_connection" "bedrock" {
  name              = "bedrock"
  auth_type         = "aws-iam"
  region            = "us-east-1"
  customer_role_arn = var.role_arn
  models            = ["anthropic.claude-sonnet-4"]
}

resource "fastly_ai_runtime_control_provider_connection" "vertex" {
  name                  = "vertex"
  auth_type             = "gcp-iam"
  region                = "us-central1"
  pool_id               = "my-pool"
  workload_provider_id  = "my-provider"
  service_account_email = "sa@project.iam.gserviceaccount.com"
  project_id            = "my-project"
  project_number        = "123456789012"
  models                = ["gemini-2.5-pro"]
}

output "role_arn" {
  value = fastly_ai_runtime_control_provider_connection.bedrock.customer_role_arn
}

output "auth_type" {
  value = fastly_ai_runtime_control_provider_connection.vertex.auth_type
}

output "region" {
  value = fastly_ai_runtime_control_provider_connection.vertex.region
}
`)

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("preview blocked: %#v (preflight: %#v)", result.Issues, result.Analysis.Findings)
	}
	if len(result.Changes) != 1 || result.Changes[0].Path != "main.tf" {
		t.Fatalf("changes = %#v, want main.tf only", result.Changes)
	}
	want := `resource "fastly_ai_runtime_control_provider_connection" "bedrock" {
  name              = "bedrock"
  auth_type         = "aws-iam"
  region            = "us-east-1"
  authentication = {
    customer_role_arn = var.role_arn
  }
  models            = ["anthropic.claude-sonnet-4"]
}

resource "fastly_ai_runtime_control_provider_connection" "vertex" {
  name                  = "vertex"
  auth_type             = "gcp-iam"
  region                = "us-central1"
  authentication = {
    pool_id               = "my-pool"
    workload_provider_id  = "my-provider"
    service_account_email = "sa@project.iam.gserviceaccount.com"
    project_id            = "my-project"
    project_number        = "123456789012"
  }
  models                = ["gemini-2.5-pro"]
}

output "role_arn" {
  value = fastly_ai_runtime_control_provider_connection.bedrock.authentication.customer_role_arn
}

output "auth_type" {
  value = fastly_ai_runtime_control_provider_connection.vertex.auth_type
}

output "region" {
  value = fastly_ai_runtime_control_provider_connection.vertex.region
}
`
	if got := string(result.Changes[0].After); got != want {
		t.Errorf("rewritten main.tf differs from the golden:\n%s", got)
	}
	requireTargetSchemaShape(t, want)
	requireStableAfterApply(t, dir, result)
}
