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
