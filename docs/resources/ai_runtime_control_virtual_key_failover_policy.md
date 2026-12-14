---
page_title: "fastly_ai_runtime_control_virtual_key_failover_policy Resource - fastly"
subcategory: ""
description: |-
  Manages the failover policy of a Fastly AI Runtime Control virtual key.
---

# fastly_ai_runtime_control_virtual_key_failover_policy (Resource)

Manages the failover policy of a Fastly AI Runtime Control virtual key: an
ordered list of provider connections, and the conditions that cause a request
to fail over to the next one.

A virtual key's failover policy can't be deleted, so destroying this resource
resets it instead: the targets are removed and every failover condition is
enabled.

## Example Usage

```terraform
resource "fastly_ai_runtime_control_virtual_key_failover_policy" "example" {
  key_id = fastly_ai_runtime_control_virtual_key.example.id

  target {
    provider_connection_id = fastly_ai_runtime_control_provider_connection.primary.id
  }

  target {
    provider_connection_id = fastly_ai_runtime_control_provider_connection.fallback.id
  }

  timeout_enabled = false
}
```

## Schema

### Required

- `key_id` (String) The ID of the virtual key this failover policy applies to.

### Optional

- `rate_limit_429_enabled` (Boolean) Whether `429` rate-limit responses trigger failover. Default `true`.
- `server_error_5xx_enabled` (Boolean) Whether `5xx` server errors trigger failover. Default `true`.
- `target` (Block List) The ordered list of provider connections requests are sent to. The first entry is the primary connection; subsequent entries are fallbacks, tried in order. Deleting a provider connection removes it from this list. (see [below for nested schema](#nestedblock--target))
- `timeout_enabled` (Boolean) Whether timeouts trigger failover. Default `true`.

### Read-Only

- `id` (String) The ID of the virtual key this failover policy applies to. Same as `key_id`.

<a id="nestedblock--target"></a>
### Nested Schema for `target`

Required:

- `provider_connection_id` (String) The ID of the provider connection.

## Import

Failover policies are imported using the virtual key ID.

```shell
terraform import fastly_ai_runtime_control_virtual_key_failover_policy.example VIRTUAL_KEY_ID
```
