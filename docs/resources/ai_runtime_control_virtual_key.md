---
page_title: "fastly_ai_runtime_control_virtual_key Resource - fastly"
subcategory: ""
description: |-
  Manages a Fastly AI Runtime Control virtual key.
---

# fastly_ai_runtime_control_virtual_key (Resource)

Manages a Fastly AI Runtime Control virtual key, which clients use to
authenticate requests sent through AI Runtime Control. Usage and session logs
are attributed to the key that made each request.

The key's access token is only returned when the key is created, and is stored
in `authentication.access_token`. It can't be retrieved again, so protect your
Terraform state accordingly.

~> **Note:** Removing `expires_at` forces a new virtual key, with a new access
token, to be created.

~> **Note:** Deleting a virtual key also deletes its AI Firewall configuration.

## Example Usage

```terraform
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

output "access_token" {
  value     = fastly_ai_runtime_control_virtual_key.example.authentication.access_token
  sensitive = true
}
```

## Schema

### Required

- `name` (String) The display name of the virtual key.
- `provider_name` (String) The AI model provider name, e.g. `Anthropic`.

### Optional

- `expires_at` (String) The date and time the virtual key expires, in RFC 3339 format. Removing this forces a new virtual key to be created.
- `rpm_limit` (Number) The requests-per-minute rate limit for this virtual key. Omit for no limit.
- `security_action` (String) The action AI Firewall takes when it detects a violation on a request made with this virtual key. Only applies when `security_enabled` is `true`. One of `log`, `block`, or `replace`.
- `security_enabled` (Boolean) Whether AI Firewall is enabled for requests made with this virtual key.
- `spend_limit_enabled` (Boolean) Whether a spend limit is enabled for this virtual key. Default `false`.
- `tpm_limit` (Number) The tokens-per-minute rate limit for this virtual key. Omit for no limit.

### Read-Only

- `authentication` (Attributes) Credential material for the virtual key. (see [below for nested schema](#nestedatt--authentication))
- `created_at` (String) Timestamp (UTC) of when the virtual key was created.
- `created_by` (String) The display name of the user who created the virtual key.
- `id` (String) The ID of the virtual key.
- `last_used_at` (String) Timestamp (UTC) of when the virtual key was last used to make a request.
- `spend_limit_enabled_on` (String) Timestamp (UTC) of when `spend_limit_enabled` was last set to `true`. Not cleared when the spend limit is later disabled.
- `type` (String) The type of the resource.
- `updated_at` (String) Timestamp (UTC) of when the virtual key was last updated.
- `user_id` (String) The ID of the user who created the virtual key.

<a id="nestedatt--authentication"></a>
### Nested Schema for `authentication`

Read-Only:

- `access_token` (String, Sensitive) The access token for this virtual key. Only returned when the key is created, and can't be retrieved again afterward.

## Import

Virtual keys are imported using the virtual key ID. The access token isn't
returned after creation, so `authentication` is empty after an import.

```shell
terraform import fastly_ai_runtime_control_virtual_key.example VIRTUAL_KEY_ID
```
