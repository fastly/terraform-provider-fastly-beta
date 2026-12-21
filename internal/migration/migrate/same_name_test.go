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
