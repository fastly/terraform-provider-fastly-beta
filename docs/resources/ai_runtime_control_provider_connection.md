---
page_title: "fastly_ai_runtime_control_provider_connection Resource - fastly"
subcategory: ""
description: |-
  Manages a Fastly AI Runtime Control provider connection.
---

# fastly_ai_runtime_control_provider_connection (Resource)

Manages a Fastly AI Runtime Control provider connection, which holds the
credentials used to send requests to an AI provider on your behalf, along with
the set of models the connection is allowed to use. Each account is limited to
25 provider connections.

A connection authenticates in one of three ways, selected by `auth_type`:

* `api-key` (default): authenticates with the provider's API key. Requires
  `base_url` and `authentication.api_key`.
* `aws-iam`: authenticates with Amazon Bedrock by assuming an IAM role in your
  AWS account. Requires `name = "bedrock"`, `region`, and
  `authentication.customer_role_arn`.
* `gcp-iam`: authenticates with Google Vertex AI through workload identity
  federation. Requires `name = "vertex"`, `region`, and every Google Cloud field
  in `authentication`.

~> **Note:** None of the `authentication` values are returned by the API, so
changes made outside of Terraform are not detected. A change to `secret_id`
indicates the credentials were changed outside of Terraform.

~> **Note:** Deleting a provider connection also removes it from the failover
policy of every virtual key that targets it. A virtual key whose only target
was this connection is left with no failover targets.

## Example Usage

```terraform
resource "fastly_ai_runtime_control_provider_connection" "openai" {
  name     = "openai"
  base_url = "https://api.openai.com"
  models   = ["gpt-4o", "gpt-4o-mini"]

  authentication = {
    api_key = var.openai_api_key
  }
}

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

## Schema

### Required

- `authentication` (Attributes) Credentials used to authenticate with the provider. Which fields are required depends on `auth_type`. None of these values are returned by the API, so changes made outside of Terraform are not detected. (see [below for nested schema](#nestedatt--authentication))
- `models` (Set of String) The set of AI model identifiers this provider connection is allowed to use, e.g. `["gpt-4o", "gpt-4o-mini"]`.
- `name` (String) The display name of the provider connection. Must be `bedrock` when `auth_type` is `aws-iam`, and `vertex` when `auth_type` is `gcp-iam`. Changing this forces a new provider connection to be created.

### Optional

- `auth_type` (String) How AI Runtime Control authenticates with the provider. One of `api-key`, `aws-iam`, or `gcp-iam`. Default `api-key`. `api-key` authenticates with the provider's API key, `aws-iam` assumes an IAM role in your AWS account to call Amazon Bedrock, and `gcp-iam` uses workload identity federation to call Google Vertex AI. Changing this forces a new provider connection to be created.
- `base_url` (String) The base URL of the provider's API, e.g. `https://api.openai.com`. Required when `auth_type` is `api-key`, and not allowed otherwise. Must be an absolute `http` or `https` URL without a trailing slash or `/v1` suffix, which is appended automatically.
- `region` (String) The cloud region API requests are sent to, e.g. `us-east-1` for Amazon Bedrock or `us-central1` for Google Vertex AI. Required when `auth_type` is `aws-iam` or `gcp-iam`, and not allowed otherwise.

### Read-Only

- `created_at` (String) Timestamp (UTC) of when the provider connection was created.
- `id` (String) The ID of the provider connection.
- `secret_id` (String) An opaque identifier for the secret material backing this provider connection. Not the secret itself. A change in this value indicates the credentials were changed outside of Terraform.
- `updated_at` (String) Timestamp (UTC) of when the provider connection was last updated.

<a id="nestedatt--authentication"></a>
### Nested Schema for `authentication`

Optional:

- `api_key` (String, Sensitive) The provider's secret API key. Required when `auth_type` is `api-key`.
- `customer_role_arn` (String) The ARN of the IAM role in your AWS account that AI Runtime Control assumes to call Amazon Bedrock. Required when `auth_type` is `aws-iam`. The role's trust policy must reference the role ARN and external ID returned by the [Bedrock setup information](https://www.fastly.com/documentation/reference/api/ai-runtime-control/providers) endpoint.
- `pool_id` (String) The Google Cloud workload identity pool ID. Required when `auth_type` is `gcp-iam`. Must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter.
- `project_id` (String) The Google Cloud project ID. Required when `auth_type` is `gcp-iam`.
- `project_number` (String) The Google Cloud project number. Required when `auth_type` is `gcp-iam`.
- `service_account_email` (String) The email of the Google Cloud service account to impersonate. Required when `auth_type` is `gcp-iam`.
- `workload_provider_id` (String) The Google Cloud workload identity provider ID. Required when `auth_type` is `gcp-iam`. Must be 4 to 32 lowercase letters, digits, or hyphens, starting with a letter.

## Import

Provider connections are imported using the provider connection ID. The
`authentication` values can't be imported, so the first `apply` after an import
sends them to the API.

```shell
terraform import fastly_ai_runtime_control_provider_connection.example PROVIDER_CONNECTION_ID
```
