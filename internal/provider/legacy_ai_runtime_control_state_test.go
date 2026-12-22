package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// These tests drive the real UpgradeResourceState RPC with SDKv2-shaped JSON
// state, as Terraform Core persists it for the same-name legacy resources.

func upgradeLegacyState(t *testing.T, typeName, raw string) map[string]tftypes.Value {
	t.Helper()
	server := domainTestServer(t)
	resp, err := server.UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{
		TypeName: typeName, Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(raw)},
	})
	if err != nil || rpcHasError(resp.Diagnostics) {
		t.Fatalf("UpgradeResourceState: %v %v", err, resp.Diagnostics)
	}
	return targetAttrs(t, server, typeName, resp.UpgradedState)
}

func nestedString(t *testing.T, attrs map[string]tftypes.Value, block, name string) string {
	t.Helper()
	var nested map[string]tftypes.Value
	if err := attrs[block].As(&nested); err != nil {
		t.Fatal(err)
	}
	s, ok := stringAttr(t, nested, name)
	if !ok {
		t.Fatalf("%s.%s is null", block, name)
	}
	return s
}

func TestLegacyAIRuntimeControlProviderConnectionStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_provider_connection", `{
		"id": "pc-id",
		"name": "openai",
		"api_key": "secret",
		"base_url": "https://api.openai.com",
		"models": ["gpt-4o"],
		"secret_id": "secret-id",
		"created_at": "2026-12-01T00:00:00Z",
		"updated_at": "2026-12-02T00:00:00Z"
	}`)

	if got := nestedString(t, attrs, "authentication", "api_key"); got != "secret" {
		t.Fatalf("authentication.api_key = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "auth_type"); got != "api-key" {
		t.Fatalf("auth_type = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "base_url"); got != "https://api.openai.com" {
		t.Fatalf("base_url = %q", got)
	}
	if _, present := attrs["api_key"]; present {
		t.Fatal("api_key must not exist at the top level of the target schema")
	}
}

// 10.6.0 added IAM auth types with top-level credential fields, and SDKv2
// writes unset optional strings as "".
func TestLegacyAIRuntimeControlProviderConnectionAWSIAMStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_provider_connection", `{
		"id": "pc-id",
		"name": "bedrock",
		"auth_type": "aws-iam",
		"api_key": "",
		"base_url": "",
		"region": "us-east-1",
		"customer_role_arn": "arn:aws:iam::123456789012:role/bedrock",
		"pool_id": "",
		"workload_provider_id": "",
		"service_account_email": "",
		"project_id": "",
		"project_number": "",
		"models": ["anthropic.claude-sonnet-4"],
		"secret_id": "secret-id",
		"created_at": "2026-12-01T00:00:00Z",
		"updated_at": "2026-12-02T00:00:00Z"
	}`)

	if got, _ := stringAttr(t, attrs, "auth_type"); got != "aws-iam" {
		t.Fatalf("auth_type = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "region"); got != "us-east-1" {
		t.Fatalf("region = %q", got)
	}
	if got := nestedString(t, attrs, "authentication", "customer_role_arn"); got != "arn:aws:iam::123456789012:role/bedrock" {
		t.Fatalf("authentication.customer_role_arn = %q", got)
	}
	if _, ok := stringAttr(t, attrs, "base_url"); ok {
		t.Fatal("an empty legacy base_url must become null")
	}
	var auth map[string]tftypes.Value
	if err := attrs["authentication"].As(&auth); err != nil {
		t.Fatal(err)
	}
	if !auth["api_key"].IsNull() {
		t.Fatal("an empty legacy api_key must become null")
	}
}

func TestLegacyAIRuntimeControlProviderConnectionGCPIAMStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_provider_connection", `{
		"id": "pc-id",
		"name": "vertex",
		"auth_type": "gcp-iam",
		"api_key": "",
		"base_url": "",
		"region": "us-central1",
		"customer_role_arn": "",
		"pool_id": "my-pool",
		"workload_provider_id": "my-provider",
		"service_account_email": "sa@project.iam.gserviceaccount.com",
		"project_id": "my-project",
		"project_number": "123456789012",
		"models": ["gemini-2.5-pro"],
		"secret_id": "secret-id",
		"created_at": "2026-12-01T00:00:00Z",
		"updated_at": "2026-12-02T00:00:00Z"
	}`)

	if got, _ := stringAttr(t, attrs, "auth_type"); got != "gcp-iam" {
		t.Fatalf("auth_type = %q", got)
	}
	if got, _ := stringAttr(t, attrs, "region"); got != "us-central1" {
		t.Fatalf("region = %q", got)
	}
	for name, want := range map[string]string{
		"pool_id":               "my-pool",
		"workload_provider_id":  "my-provider",
		"service_account_email": "sa@project.iam.gserviceaccount.com",
		"project_id":            "my-project",
		"project_number":        "123456789012",
	} {
		if got := nestedString(t, attrs, "authentication", name); got != want {
			t.Fatalf("authentication.%s = %q, want %q", name, got, want)
		}
	}
}

// A connection created before 10.6.0 has an empty auth_type until the next
// refresh under 10.6.0.
func TestLegacyAIRuntimeControlProviderConnectionEmptyAuthTypeStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_provider_connection", `{
		"id": "pc-id",
		"name": "openai",
		"auth_type": "",
		"api_key": "secret",
		"base_url": "https://api.openai.com",
		"region": "",
		"models": ["gpt-4o"],
		"secret_id": "secret-id",
		"created_at": "2026-12-01T00:00:00Z",
		"updated_at": "2026-12-02T00:00:00Z"
	}`)

	if got, _ := stringAttr(t, attrs, "auth_type"); got != "api-key" {
		t.Fatalf("auth_type = %q", got)
	}
	if _, ok := stringAttr(t, attrs, "region"); ok {
		t.Fatal("an empty legacy region must become null")
	}
	if got := nestedString(t, attrs, "authentication", "api_key"); got != "secret" {
		t.Fatalf("authentication.api_key = %q", got)
	}
}

func TestLegacyAIRuntimeControlVirtualKeyStateUpgrade(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_virtual_key", `{
		"id": "key-id",
		"access_token": "token",
		"created_at": "2026-12-01T00:00:00Z",
		"created_by": "Jane",
		"expires_at": "",
		"last_used_at": "",
		"model": "claude-sonnet-4-20250514",
		"name": "key",
		"provider_name": "Anthropic",
		"rpm_limit": 0,
		"security_action": "block",
		"security_enabled": true,
		"spend_limit_enabled": false,
		"spend_limit_enabled_on": "",
		"tpm_limit": 1000,
		"type": "virtual_key",
		"updated_at": "2026-12-02T00:00:00Z",
		"user_id": "user-id"
	}`)

	if got := nestedString(t, attrs, "authentication", "access_token"); got != "token" {
		t.Fatalf("authentication.access_token = %q", got)
	}
	if _, present := attrs["model"]; present {
		t.Fatal("model must not exist in the target schema")
	}
	if !attrs["rpm_limit"].IsNull() {
		t.Fatal("a legacy rpm_limit of 0 means no limit and must become null")
	}
	if _, ok := stringAttr(t, attrs, "expires_at"); ok {
		t.Fatal("an empty legacy expires_at must become null")
	}
}
