---
page_title: "fastly_configstore_entries Resource - fastly"
subcategory: ""
description: |-
  Migration only. Use fastly-tf-migrate for legacy Config Store entries and fastly_configstore_items for managed keys.
---

# fastly_configstore_entries (Migration only)

**Do not declare this resource with the dual-model provider.** Terraform needs
this type to process existing state from the legacy Fastly provider (SDKv2).
Use `fastly_configstore_items` to manage keys in a `fastly_configstore`.

## Migrating an existing configuration

Run `fastly-tf-migrate` in the directory containing your legacy configuration.
Review the analysis and dry run before writing changes.

```shell
fastly-tf-migrate analyze .
fastly-tf-migrate migrate --dry-run .
fastly-tf-migrate migrate --write .
```

- With `manage_entries = true`, the CLI generates a move to `fastly_configstore_items`.
  Terraform manages the declared keys. Future external additions stay unmanaged.
- With `manage_entries = false` or omitted, review the collections listed by
  `--write`. Type `forget` to confirm all listed collections. The CLI writes a
  `removed` block with `destroy = false` for each one. When you apply the plan,
  Terraform forgets those resources and leaves existing keys and values
  unchanged in Fastly. If Terraform recreates a Config Store later, it will no longer
  populate it with the originally configured entries.

Review the Terraform plan before applying it. Verify that the store ID stays
the same and that the plan makes no changes to remote entries.
