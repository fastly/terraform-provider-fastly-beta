output "app_token" {
  value     = fastly_ai_runtime_control_virtual_key.app.authentication.access_token
  sensitive = true
}

output "batch_key" {
  value = "${fastly_ai_runtime_control_virtual_key.batch.name}:${fastly_ai_runtime_control_virtual_key.batch.id}"
}

output "openai_secret_id" {
  value = fastly_ai_runtime_control_provider_connection.openai.secret_id
}
