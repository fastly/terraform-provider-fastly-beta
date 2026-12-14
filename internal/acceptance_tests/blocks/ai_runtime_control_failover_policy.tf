resource "fastly_ai_runtime_control_provider_connection" "primary" {
  name     = "{{.NAME}}-primary"
  base_url = "https://api.anthropic.com"
  models   = ["claude-sonnet-4-20250514"]

  authentication = {
    api_key = "test-api-key"
  }
}

resource "fastly_ai_runtime_control_provider_connection" "fallback" {
  name     = "{{.NAME}}-fallback"
  base_url = "https://api.anthropic.com"
  models   = ["claude-sonnet-4-20250514"]

  authentication = {
    api_key = "test-api-key"
  }
}

resource "fastly_ai_runtime_control_virtual_key" "test" {
  name          = "{{.NAME}}"
  provider_name = "Anthropic"
}

resource "fastly_ai_runtime_control_virtual_key_failover_policy" "test" {
  key_id = fastly_ai_runtime_control_virtual_key.test.id
{{.TARGETS}}
{{- if .TIMEOUT_DISABLED}}
  timeout_enabled = false
{{- end}}
}
