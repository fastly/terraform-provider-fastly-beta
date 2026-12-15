---
page_title: "fastly_ai_runtime_control_virtual_keys Data Source - fastly"
subcategory: ""
description: |-
  Use this data source to retrieve Fastly AI Runtime Control virtual keys.
---

# fastly_ai_runtime_control_virtual_keys (Data Source)

Use this data source to retrieve Fastly AI Runtime Control virtual keys,
optionally filtered by provider or name. Access tokens are never returned.

## Example Usage

```terraform
data "fastly_ai_runtime_control_virtual_keys" "anthropic" {
  provider_name = "Anthropic"
}

output "virtual_key_ids" {
  value = data.fastly_ai_runtime_control_virtual_keys.anthropic.virtual_keys[*].id
}
```

## Schema

### Optional

- `include_deleted` (Boolean) Include deleted virtual keys in the results. Default `false`.
- `provider_name` (String) Filter the results by AI model provider name.
- `search` (String) Filter the results to virtual keys whose name contains this substring.

### Read-Only

- `id` (String) Terraform data source identifier.
- `total` (Number) The total number of virtual keys returned.
- `virtual_keys` (Attributes List) The virtual keys matching the given filters. (see [below for nested schema](#nestedatt--virtual_keys))

<a id="nestedatt--virtual_keys"></a>
### Nested Schema for `virtual_keys`

Read-Only:

- `created_at` (String) Timestamp (UTC) of when the virtual key was created.
- `created_by` (String) The display name of the user who created the virtual key.
- `customer_id` (String) The ID of the customer account that owns the virtual key.
- `deleted_at` (String) Timestamp (UTC) of when the virtual key was deleted. Only set when `include_deleted` is `true`.
- `expires_at` (String) The date and time the virtual key expires, in RFC 3339 format. Null if the virtual key doesn't expire.
- `id` (String) The ID of the virtual key.
- `last_used_at` (String) Timestamp (UTC) of when the virtual key was last used to make a request. Null if the virtual key has never been used.
- `name` (String) The display name of the virtual key.
- `provider` (String) The AI model provider name.
- `rpm_limit` (Number) The requests-per-minute rate limit for the virtual key. Null if there is no limit.
- `security_action` (String) The action AI Firewall takes when it detects a violation. One of `log`, `block`, or `replace`. Null if it has not been set.
- `security_enabled` (Boolean) Whether AI Firewall is enabled for requests made with the virtual key.
- `spend_limit_enabled` (Boolean) Whether a spend limit is enabled for the virtual key.
- `spend_limit_enabled_on` (String) Timestamp (UTC) of when `spend_limit_enabled` was last set to `true`. Null if it has never been enabled.
- `tpm_limit` (Number) The tokens-per-minute rate limit for the virtual key. Null if there is no limit.
- `type` (String) The type of the resource.
- `updated_at` (String) Timestamp (UTC) of when the virtual key was last updated.
- `user_id` (String) The ID of the user who created the virtual key.
- `user_name` (String) The display name of the user who created the virtual key.
