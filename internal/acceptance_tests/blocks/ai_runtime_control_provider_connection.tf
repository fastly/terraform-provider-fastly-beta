resource "fastly_ai_runtime_control_provider_connection" "test" {
  name     = "{{.NAME}}"
  base_url = "https://api.openai.com"
  models   = [{{.MODELS}}]

  authentication = {
    api_key = "{{.API_KEY}}"
  }
}
