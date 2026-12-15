resource "fastly_ai_runtime_control_provider_connection" "test" {
  name      = "bedrock"
  auth_type = "aws-iam"
  region    = "{{.REGION}}"
  models    = ["anthropic.claude-sonnet-4-20250514-v1:0"]

  authentication = {
    customer_role_arn = "{{.ROLE_ARN}}"
  }
}
