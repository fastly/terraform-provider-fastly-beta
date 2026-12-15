---
page_title: "fastly_ai_runtime_control_providers Data Source - fastly"
subcategory: ""
description: |-
  Use this data source to retrieve the AI providers supported by Fastly AI Runtime Control, with each provider's available models.
---

# fastly_ai_runtime_control_providers (Data Source)

Use this data source to retrieve the AI providers supported by Fastly AI
Runtime Control, with each provider's available models.

## Example Usage

```terraform
data "fastly_ai_runtime_control_providers" "available" {}

output "anthropic_models" {
  value = one([
    for p in data.fastly_ai_runtime_control_providers.available.providers : p.models[*].id if p.id == "anthropic"
  ])
}
```

## Schema

### Read-Only

- `id` (String) Terraform data source identifier.
- `providers` (Attributes List) The AI providers supported by AI Runtime Control, with each provider's available models nested within. (see [below for nested schema](#nestedatt--providers))
- `total` (Number) The total number of providers returned.

<a id="nestedatt--providers"></a>
### Nested Schema for `providers`

Read-Only:

- `default_base_url` (String) The default API base URL for the provider.
- `display_name` (String) The human-readable name of the provider, e.g. `Anthropic`.
- `id` (String) The provider identifier, e.g. `anthropic`.
- `models` (Attributes List) The models available from this provider. (see [below for nested schema](#nestedatt--providers--models))

<a id="nestedatt--providers--models"></a>
### Nested Schema for `providers.models`

Read-Only:

- `display_name` (String) The human-readable name of the model, e.g. `Claude Sonnet 4`.
- `id` (String) The model identifier, e.g. `claude-sonnet-4-20250514`.
- `provider_id` (String) The ID of the provider this model belongs to.
