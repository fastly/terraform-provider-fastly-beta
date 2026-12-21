package migrate

import (
	"strings"
	"testing"
)

const lock106 = `provider "registry.terraform.io/fastly/fastly" {
  version     = "10.6.0"
  constraints = ">= 10.0.0"
}
`

func TestPlanObjectStorageAccessKeysKeepsConfiguration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, ".terraform.lock.hcl", lock106)
	writeConfig(t, dir, "main.tf", `resource "fastly_object_storage_access_keys" "ci" {
  description = "ci"
  permission  = "read-only-objects"
  buckets     = ["assets"]
}

output "access_key_id" {
  value = fastly_object_storage_access_keys.ci.access_key_id
}
`)

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("preview blocked: %#v (preflight: %#v)", result.Issues, result.Analysis.Findings)
	}
	if len(result.Moves) != 0 {
		t.Fatalf("moves = %#v, want none: the resource keeps its type name", result.Moves)
	}
	for _, change := range result.Changes {
		if change.Path == "main.tf" && string(change.Before) != string(change.After) {
			t.Fatalf("main.tf changed:\n%s", change.After)
		}
	}
}

func TestPlanObjectStorageAccessKeysBlocksSecretReference(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, ".terraform.lock.hcl", lock106)
	writeConfig(t, dir, "main.tf", `resource "fastly_object_storage_access_keys" "ci" {
  description = "ci"
  permission  = "read-only-objects"
}

output "secret_key" {
  value     = fastly_object_storage_access_keys.ci.secret_key
  sensitive = true
}
`)

	result := newPlan(t, dir)
	if !result.Blocked() {
		t.Fatalf("preview was not blocked; changes: %#v", result.Changes)
	}
	var messages []string
	for _, finding := range result.Analysis.Findings {
		messages = append(messages, finding.Message)
	}
	if joined := strings.Join(messages, "\n"); !strings.Contains(joined, "secret_key") {
		t.Fatalf("findings do not mention secret_key:\n%s", joined)
	}
}

func TestPlanObjectStorageAccessKeysKeepsCorrectedSecretReference(t *testing.T) {
	t.Parallel()
	const reference = "fastly_object_storage_access_keys.ci.authentication.secret_key"
	dir := t.TempDir()
	writeConfig(t, dir, ".terraform.lock.hcl", lock106)
	writeConfig(t, dir, "main.tf", `resource "fastly_object_storage_access_keys" "ci" {
  description = "ci"
  permission  = "read-only-objects"
}

output "secret_key" {
  value     = `+reference+`
  sensitive = true
}
`)

	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("preview blocked: %#v (preflight: %#v)", result.Issues, result.Analysis.Findings)
	}
	for _, change := range result.Changes {
		if change.Path == "main.tf" && !strings.Contains(string(change.After), "value     = "+reference) {
			t.Fatalf("the corrected reference was rewritten:\n%s", change.After)
		}
	}
}

// The SDKv2 provider can't upgrade this state, so a legacy pin must move to
// the target provider even when the module has no service.
func TestPlanSameNameUpgradeMigratesLegacyProvider(t *testing.T) {
	t.Parallel()
	const legacyProvider = `terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "~> 10.0"
    }
  }
}

provider "fastly" {
  api_key = var.token
}
`
	for name, resource := range map[string]string{
		"object storage access key": `resource "fastly_object_storage_access_keys" "ci" {
  description = "ci"
  permission  = "read-only-objects"
}
`,
		"AI Runtime Control provider connection": `resource "fastly_ai_runtime_control_provider_connection" "openai" {
  name     = "openai"
  api_key  = var.openai_key
  base_url = "https://api.openai.com"
  models   = ["gpt-4o"]
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir, ".terraform.lock.hcl", lock106)
			writeConfig(t, dir, "main.tf", legacyProvider+"\n"+resource)

			result := newPlan(t, dir)
			if result.Blocked() {
				t.Fatalf("preview blocked: %#v (preflight: %#v)", result.Issues, result.Analysis.Findings)
			}
			got := changedFile(t, result, "main.tf")
			for _, want := range []string{`version = ">= 20.0.0"`, "api_token = var.token"} {
				if !strings.Contains(got, want) {
					t.Errorf("main.tf is missing %q:\n%s", want, got)
				}
			}
			if strings.Contains(got, "~> 10.0") {
				t.Errorf("main.tf kept the legacy provider pin:\n%s", got)
			}
		})
	}
}

func TestPlanSameNameUpgradeAddsNoProviderRequirement(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir, ".terraform.lock.hcl", lock106)
	writeConfig(t, dir, "main.tf", `resource "fastly_object_storage_access_keys" "ci" {
  description = "ci"
  permission  = "read-only-objects"
}
`)

	result := newPlan(t, dir)
	if result.Blocked() || len(result.Changes) != 0 {
		t.Fatalf("a module that may already use the target provider changed: %#v", result)
	}
}
