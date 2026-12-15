terraform {
  required_providers {
    fastly = {
      source = "fastly/fastly-beta"
    }
  }
}

provider "fastly" {
  # API token set via FASTLY_API_TOKEN environment variable
}

variable "anthropic_api_key" {
  type      = string
  sensitive = true
}

variable "openai_api_key" {
  type      = string
  sensitive = true
}

resource "fastly_ai_runtime_control_provider_connection" "anthropic" {
  name     = "anthropic"
  base_url = "https://api.anthropic.com"
  models   = ["claude-sonnet-4-20250514"]

  authentication = {
    api_key = var.anthropic_api_key
  }
}

resource "fastly_ai_runtime_control_provider_connection" "openai" {
  name     = "openai"
  base_url = "https://api.openai.com"
  models   = ["gpt-4o", "gpt-4o-mini"]

  authentication = {
    api_key = var.openai_api_key
  }
}

resource "fastly_ai_runtime_control_virtual_key" "example" {
  name          = "example"
  provider_name = "Anthropic"
  expires_at    = "2027-12-31T23:59:59Z"

  security_enabled    = true
  security_action     = "block"
  rpm_limit           = 600
  tpm_limit           = 100000
  spend_limit_enabled = true
}

resource "fastly_ai_runtime_control_virtual_key_failover_policy" "example" {
  key_id = fastly_ai_runtime_control_virtual_key.example.id

  target {
    provider_connection_id = fastly_ai_runtime_control_provider_connection.anthropic.id
  }

  target {
    provider_connection_id = fastly_ai_runtime_control_provider_connection.openai.id
  }

  rate_limit_429_enabled = true
  timeout_enabled        = true
}

data "fastly_ai_runtime_control_providers" "available" {}

output "virtual_key_access_token" {
  value     = fastly_ai_runtime_control_virtual_key.example.authentication.access_token
  sensitive = true
}
