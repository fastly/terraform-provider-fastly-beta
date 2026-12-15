resource "fastly_ai_runtime_control_provider_connection" "test" {
  name     = "{{.NAME}}"
  base_url = "https://api.openai.com"
  models   = ["gpt-4o"]

  authentication = {
    api_key = "test-api-key"
  }
}

resource "fastly_ai_runtime_control_virtual_key" "test" {
  name          = "{{.NAME}}"
  provider_name = "Anthropic"
}

data "fastly_ai_runtime_control_providers" "test" {}

data "fastly_ai_runtime_control_provider_connections" "test" {
  depends_on = [fastly_ai_runtime_control_provider_connection.test]
}

data "fastly_ai_runtime_control_virtual_keys" "test" {
  search     = "{{.NAME}}"
  depends_on = [fastly_ai_runtime_control_virtual_key.test]
}
