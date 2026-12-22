package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// These resources keep their legacy type name and state shape, so SDKv2 state
// must decode into the current schema without an upgrader.

func TestLegacyUnchangedStateDecodes(t *testing.T) {
	cases := []struct {
		typeName string
		raw      string
		want     map[string]string
	}{
		{
			typeName: "fastly_bot_management_bot",
			raw: `{
				"id": "ws-id/cat_ai_crawler/bot_gptbot",
				"workspace_id": "ws-id",
				"category_id": "cat_ai_crawler",
				"bot_id": "bot_gptbot",
				"action": "block",
				"name": "GPTBot"
			}`,
			want: map[string]string{
				"id":           "ws-id/cat_ai_crawler/bot_gptbot",
				"workspace_id": "ws-id",
				"category_id":  "cat_ai_crawler",
				"bot_id":       "bot_gptbot",
				"action":       "block",
				"name":         "GPTBot",
			},
		},
		{
			typeName: "fastly_bot_management_category",
			raw: `{
				"id": "ws-id/cat_ai_crawler",
				"workspace_id": "ws-id",
				"category_id": "cat_ai_crawler",
				"action": "block",
				"name": "AI Crawler",
				"description": "Crawlers that collect AI training data."
			}`,
			want: map[string]string{
				"id":           "ws-id/cat_ai_crawler",
				"workspace_id": "ws-id",
				"category_id":  "cat_ai_crawler",
				"action":       "block",
				"name":         "AI Crawler",
				"description":  "Crawlers that collect AI training data.",
			},
		},
		{
			typeName: "fastly_bot_management_workspace",
			raw: `{
				"id": "ws-id",
				"workspace_id": "ws-id",
				"name": "production",
				"description": "",
				"protection_mode": "block"
			}`,
			want: map[string]string{
				"id":              "ws-id",
				"workspace_id":    "ws-id",
				"name":            "production",
				"protection_mode": "block",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			attrs := upgradeLegacyState(t, tc.typeName, tc.raw)
			for name, want := range tc.want {
				if got, _ := stringAttr(t, attrs, name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestLegacyFailoverPolicyStateKeepsTargetsAndTriggers(t *testing.T) {
	attrs := upgradeLegacyState(t, "fastly_ai_runtime_control_virtual_key_failover_policy", `{
		"id": "key-id",
		"key_id": "key-id",
		"timeout_enabled": true,
		"rate_limit_429_enabled": false,
		"server_error_5xx_enabled": true,
		"target": [
			{"provider_connection_id": "pc-1"},
			{"provider_connection_id": "pc-2"}
		]
	}`)

	for name, want := range map[string]bool{
		"timeout_enabled":          true,
		"rate_limit_429_enabled":   false,
		"server_error_5xx_enabled": true,
	} {
		var got bool
		if err := attrs[name].As(&got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s = %t, want %t", name, got, want)
		}
	}

	var targets []tftypes.Value
	if err := attrs["target"].As(&targets); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, target := range targets {
		var fields map[string]tftypes.Value
		if err := target.As(&fields); err != nil {
			t.Fatal(err)
		}
		id, _ := stringAttr(t, fields, "provider_connection_id")
		ids = append(ids, id)
	}
	if len(ids) != 2 || ids[0] != "pc-1" || ids[1] != "pc-2" {
		t.Fatalf("target provider_connection_id values = %v, want [pc-1 pc-2] in order", ids)
	}
}
