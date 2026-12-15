variable "openai_api_key" {
  type      = string
  sensitive = true
}

resource "fastly_ai_runtime_control_provider_connection" "openai" {
  name     = "openai"
  base_url = "https://api.openai.com"
  models   = ["gpt-4o", "gpt-4o-mini"]
  api_key = var.openai_api_key
}

resource "fastly_ai_runtime_control_virtual_key" "app" {
  name          = "app"
  provider_name = "Anthropic"
  model         = "claude-sonnet-4-20250514"
  expires_at    = "2027-12-31T23:59:59Z"

  security_enabled = true
  security_action  = "block"
}

resource "fastly_ai_runtime_control_virtual_key" "batch" {
  name          = "batch"
  provider_name = "OpenAI"
}
