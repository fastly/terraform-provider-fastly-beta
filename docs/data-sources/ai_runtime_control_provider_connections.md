---
page_title: "fastly_ai_runtime_control_provider_connections Data Source - fastly"
subcategory: ""
description: |-
  Use this data source to retrieve the Fastly AI Runtime Control provider connections configured for your account.
---

# fastly_ai_runtime_control_provider_connections (Data Source)

Use this data source to retrieve the Fastly AI Runtime Control provider
connections configured for your account. Credentials are never returned.

## Example Usage

```terraform
data "fastly_ai_runtime_control_provider_connections" "all" {}

output "provider_connection_ids" {
  value = data.fastly_ai_runtime_control_provider_connections.all.provider_connections[*].id
}
```

## Schema

### Read-Only

- `id` (String) Terraform data source identifier.
- `provider_connections` (Attributes List) The provider connections configured for your account. (see [below for nested schema](#nestedatt--provider_connections))
- `total` (Number) The total number of provider connections returned.

<a id="nestedatt--provider_connections"></a>
### Nested Schema for `provider_connections`

Read-Only:

- `auth_type` (String) How AI Runtime Control authenticates with the provider. One of `api-key`, `aws-iam`, or `gcp-iam`.
- `base_url` (String) The base URL of the provider's API. Only set for `api-key` connections.
- `created_at` (String) Timestamp (UTC) of when the provider connection was created.
- `id` (String) The ID of the provider connection.
- `models` (List of String) The AI model identifiers this provider connection is allowed to use.
- `name` (String) The display name of the provider connection.
- `region` (String) The cloud region API requests are sent to. Only set for `aws-iam` and `gcp-iam` connections.
- `secret_id` (String) An opaque identifier for the secret material backing this provider connection. Not the secret itself.
- `updated_at` (String) Timestamp (UTC) of when the provider connection was last updated.
