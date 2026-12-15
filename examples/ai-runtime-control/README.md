# AI Runtime Control

Configures AI Runtime Control: two API key provider connections, a virtual key
with AI Firewall and rate limits, and a failover policy that sends requests to
the Anthropic connection first and fails over to the OpenAI connection.

## Usage

```shell
export TF_VAR_anthropic_api_key=...
export TF_VAR_openai_api_key=...
terraform apply
terraform output -raw virtual_key_access_token
```

The virtual key's access token is only returned when the key is created. It is
kept in Terraform state, so protect the state accordingly.

## Amazon Bedrock and Google Vertex AI

Provider connections can also authenticate with cloud IAM instead of an API key:

```terraform
resource "fastly_ai_runtime_control_provider_connection" "bedrock" {
  name      = "bedrock"
  auth_type = "aws-iam"
  region    = "us-east-1"
  models    = ["anthropic.claude-sonnet-4-20250514-v1:0"]

  authentication = {
    customer_role_arn = "arn:aws:iam::123456789012:role/fastly-ai-runtime-control"
  }
}

resource "fastly_ai_runtime_control_provider_connection" "vertex" {
  name      = "vertex"
  auth_type = "gcp-iam"
  region    = "us-central1"
  models    = ["gemini-2.0-flash"]

  authentication = {
    pool_id               = "fastly-ai-runtime"
    workload_provider_id  = "fastly-ai-runtime-oidc"
    service_account_email = "ai-runtime-control@my-project.iam.gserviceaccount.com"
    project_id            = "my-project"
    project_number        = "123456789012"
  }
}
```
