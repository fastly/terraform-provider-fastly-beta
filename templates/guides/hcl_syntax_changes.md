---
page_title: HCL Syntax Changes
subcategory: "Guides"
---

## HCL Syntax Changes from the 'legacy' Fastly Terraform provider

This provider incorporates a number of syntax changes which resolve
long-standing customer requests or issues, but are not backwards
compatible with the legacy Fastly Terraform provider.

**NOTE**: This guide is not a _migration_ guide; migration involves
both changes to the HCL and migration of the Terraform state file. A
migration guide for this provider will be made available at a later
date.

If you discover a syntax change while testing this provider which is
not documented in this guide, please open a support ticket with Fastly
Support to report it so that the guide can be updated.

### Service Resources

The `fastly_service_vcl` resource has been renamed to
`fastly_service_cdn_auto`, and the `fastly_service_compute` resource
has been renamed to `fastly_service_compute_auto`. The `vcl` -> `cdn`
change reflects Fastly's product naming for CDN services, and the
`auto` suffix indicates that these resources implement the _automatic
version_ workflow.

Because these resources only support the _automatic version_ workflow,
the `activate` and `stage` attributes available in the legacy provider
are not available. The `auto` service resources will always clone,
modify, and activate a new version of the service during `terraform
apply` if the plan includes changes to the service or any of its
nested blocks. This is the same behavior provided by the legacy
provider when `activate = true` and `stage = false` were used in the
resource configuration.

`fastly-tf-migrate` removes `activate = true`, `stage = false`, and an empty
or `null` `version_comment` from migrated services. It stops without changing
any files if a service sets `activate = false`, `stage = true`, or a non-empty
`version_comment`, or sets any of these from a variable or other expression
it cannot evaluate. The `auto` resources cannot represent these settings, so
remove them or move that service to the Explicit family before migrating.

### Service Settings

Settings which were top-level attributes of the service resource
in the legacy provider are now configured in a nested `settings`
block. This applies to `default_host`, `default_ttl`, `http3`,
`stale_if_error`, and `stale_if_error_ttl`. The service resources
in this provider carry only `name`, `comment`, `force_destroy`,
and `reuse` at the top level.

In the legacy provider, these settings were written this way:

```hcl
resource "fastly_service_vcl" "example" {
  name           = "example"
  default_host   = "origin.example.com"
  default_ttl    = 3600
  stale_if_error = true
}
```

In this provider, they are written this way:

```hcl
resource "fastly_service_cdn_auto" "example" {
  name = "example"

  settings {
    default_host   = "origin.example.com"
    default_ttl    = 3600
    stale_if_error = true
  }
}
```

Removing the `settings` block resets these settings to the Fastly
API's defaults, rather than leaving them at their last configured
values.

### Product Enablement

Product enablement is now available as top-level versionless
resources, and no longer available as a nested block in a `service`
resource. This change aligns with the Fastly product enablement API,
and also allows individual products to be enabled (or disabled) without
affecting the enablement status or configuration of other products on
the service.

In the legacy provider, enablement and configuration of Domain
Inspector and Next-Gen WAF on a CDN service was written this way:

```hcl
resource "fastly_service_vcl" "example" {
  name = "example"
  product_enablement {
    domain_inspector = true
	ngwaf {
	  enabled = true
	  workspace_id = <workspace id>
	  traffic_ramp = 100
	}
  }
}
```

In this provider, the same configuration is accomplished using three
resources:

```hcl
resource "fastly_service_cdn_auto" "example" {
  name = "example"
}

resource "fastly_service_product_domain_inspector" "example" {
  service_id = fastly_service_cdn_auto.example.id
}

resource "fastly_service_product_ngwaf" "example" {
  service_id = fastly_service_cdn_auto.example.id
  workspace_id = <workspace id>
  traffic_ramp = 100
}
```

The product enablement resources will enable their respective products
on the identified service when they exist, and disable their
respective products on the service when they are
removed. Additionally, the `enabled` attribute of a product enablement
resource can be used to explicitly enable or disable the product
without removing the resource from the HCL.

Unlike the legacy provider, adding a single product enablement
resource to the HCL for a service will not have any effect on _other_
products which are already enabled on the service; it is not necessary
to add product enablement resources to the HCL for every product used
on the service, only for those which you want to manage using
Terraform.

### Sensitive Attributes

A number of nested blocks in service resources, and attributes in
other resources, are marked _sensitive_ in the provider because they
contain information which is considered secret. In the legacy
provider, the presence of a sensitive attribute in a block meant that
`terraform plan` could not display the attributes of that block when
any of the attributes had changed, even if the sensitive attribute had
not changed.

Sensitive attributes have been moved into nested blocks with names
reflecting their usage by the resource. This allows `terraform plan`
to display the remaining (non-sensitive) attributes of the resource
when they have changed. The grouping is by purpose rather than by
sensitivity, so these blocks also hold attributes which are not
themselves sensitive: for example, the `tls` block contains
`ca_cert` and `hostname` as well as `client_key`.

|Where it appears|Nested block|
|---|---|
|`fastly_tls_private_key`|`private_key`|
|`fastly_integration` and the NGWAF alert integrations|`authentication`|
|`fastly_ai_runtime_control_provider_connection` and `fastly_ai_runtime_control_virtual_key`|`authentication`|
|The `backend` block|`ssl_client_secrets`|
|The `logging_https` block|`tls`|
|The `logging_elasticsearch`, `logging_kafka`, `logging_splunk`, and `logging_syslog` blocks|`tls` and `authentication`|
|All other `logging` blocks, except `logging_papertrail` and `logging_sumologic`|`authentication`|

The `backend` and `logging` blocks appear on both
`fastly_service_cdn_auto` and `fastly_service_compute_auto`.

Attribute names inside these blocks are not always the legacy
names: some lose a prefix which the block name now supplies, and a
few change outright. Check the resource reference for the names a
given block expects.

For example, the `logging_kafka` block uses both `authentication`
and `tls`. In the legacy provider, it was written this way:

```hcl
logging_kafka {
  name            = "example"
  brokers         = "kafka.example.com:9092"
  topic           = "logs"
  user            = var.kafka_user
  password        = var.kafka_password
  tls_client_cert = var.kafka_client_cert
  tls_hostname    = "kafka.example.com"
}
```

In this provider, it is written this way:

```hcl
logging_kafka {
  name    = "example"
  brokers = "kafka.example.com:9092"
  topic   = "logs"

  authentication {
    user     = var.kafka_user
    password = var.kafka_password
  }

  tls {
    client_cert = var.kafka_client_cert
    hostname    = "kafka.example.com"
  }
}
```

### Other Nested Block Attributes

The `dynamicsnippet` block has been renamed to `dynamic_snippet`.

Some nested blocks have also gained or lost attributes:

|Block|Change|
|---|---|
|`backend` (CDN)|`error_threshold` removed, `comment` added|
|`backend` (Compute)|`error_threshold` removed, `auto_loadbalance`, `comment`, and `request_condition` added|
|`image_optimizer_default_settings`|`name` removed; available on CDN services only|
|`logging_bigquery` (CDN)|`format_version` added|
|`logging_newrelicotlp` (Compute)|`format`, `format_version`, `placement`, and `response_condition` removed|
|`logging_splunk`|`request_max_bytes` and `request_max_entries` added|
|`rate_limiter` (CDN)|`ratelimiter_id` renamed to `rate_limiter_id`|

On a Compute service, `logging_newrelicotlp` now accepts only
`authentication`, `name`, `processing_region`, `region`, and `url`.
It was the only Compute logging block in the legacy provider which
accepted `format`, `format_version`, `placement`, and
`response_condition`, and they had no effect there, so a working
configuration is unlikely to set them.

### Container Item Management

In the legacy provider a number of resources which manage items in
containers offered `manage_entries` or `manage_items` attributes which
were difficult to understand and often led to confusion. These
attributes are no longer available. Each container item resource
manages only the items _explicitly_ listed in its resource block,
ignoring any other items which may be present in the container.

This change applies to `fastly_acl_entries`,
`fastly_configstore_items`, `fastly_service_cdn_acl_entries`, and
`fastly_service_dictionary_items`. Most of those resources were
renamed as well, along with the ACL resource itself:

|Legacy resource|Resource in this provider|
|---|---|
|`fastly_compute_acl`|`fastly_acl`|
|`fastly_compute_acl_entries`|`fastly_acl_entries`|
|`fastly_configstore_entries`|`fastly_configstore_items`|
|`fastly_service_acl_entries`|`fastly_service_cdn_acl_entries`|

`fastly_configstore_entries` was renamed to match the vocabulary
used in the Fastly Control Panel and API documentation.
`fastly_service_dictionary_items` kept its name.

### Domain Resources

The deprecated aliases `fastly_domain_v1` and
`fastly_domain_v1_service_link` are not available. Use
`fastly_domain` and `fastly_domain_service_link` instead; both are
also available in the legacy provider.

`fastly_domain` no longer has a separate `domain_id` attribute. Its
`id` is the domain's UUID, so a configuration which refers to
`fastly_domain.example.domain_id` must refer to
`fastly_domain.example.id` instead. `fastly_domain_service_link` is
unchanged, and its `domain_id` argument still takes that UUID.

### Next-Gen WAF

#### Rules

Next-Gen WAF rules have their own resources by rule type and scope
('account' or 'workspace'), instead of being combined into one
resource by scope and using a `type` attribute to distinguish rule
types. This change allows more thorough validation of the resource's
configuration during `terraform plan`, reducing the chances that the
rule's attributes will be rejected by the Fastly API during `terraform
apply`.

|Legacy resource and type|New resource|
|---|---|
|`fastly_ngwaf_account_rule` - `request`|`fastly_ngwaf_request_rule`|
|`fastly_ngwaf_account_rule` - `signal`|`fastly_ngwaf_signal_rule`|
|`fastly_ngwaf_workspace_rule` - `request`|`fastly_ngwaf_workspace_request_rule`|
|`fastly_ngwaf_workspace_rule` - `signal`|`fastly_ngwaf_workspace_signal_rule`|
|`fastly_ngwaf_workspace_rule` - `rate_limit`|`fastly_ngwaf_workspace_rate_limit_rule`|
|`fastly_ngwaf_workspace_rule` - `templated_signal`|`fastly_ngwaf_workspace_templated_signal_rule`|

#### Lists

Next-Gen WAF lists have their own resources by list type and scope
('account' or 'workspace'), instead of being combined into one
resource by scope and using a `type` attribute to distinguish list
types. This change allows more thorough validation of the resource's
configuration during `terraform plan`, reducing the chances that the
list's attributes will be rejected by the Fastly API during `terraform
apply`.

|Legacy resource and type|New resource|
|---|---|
|`fastly_ngwaf_account_list` - `ip`|`fastly_ngwaf_ip_list`|
|`fastly_ngwaf_account_list` - `string`|`fastly_ngwaf_string_list`|
|`fastly_ngwaf_account_list` - `country`|`fastly_ngwaf_country_list`|
|`fastly_ngwaf_account_list` - `wildcard`|`fastly_ngwaf_wildcard_list`|
|`fastly_ngwaf_account_list` - `signal`|`fastly_ngwaf_signal_list`|
|`fastly_ngwaf_workspace_list` - `ip`|`fastly_ngwaf_workspace_ip_list`|
|`fastly_ngwaf_workspace_list` - `string`|`fastly_ngwaf_workspace_string_list`|
|`fastly_ngwaf_workspace_list` - `country`|`fastly_ngwaf_workspace_country_list`|
|`fastly_ngwaf_workspace_list` - `wildcard`|`fastly_ngwaf_workspace_wildcard_list`|
|`fastly_ngwaf_workspace_list` - `signal`|`fastly_ngwaf_workspace_signal_list`|

#### Renamed Resources

|Legacy resource|Resource in this provider|
|---|---|
|`fastly_ngwaf_account_signal`|`fastly_ngwaf_signal`|
|`fastly_ngwaf_alert_{TYPE}_integration`|`fastly_ngwaf_workspace_alert_{TYPE}_integration`|
|`fastly_ngwaf_redaction`|`fastly_ngwaf_workspace_redaction`|
|`fastly_ngwaf_thresholds`|`fastly_ngwaf_workspace_threshold`|
|`fastly_ngwaf_virtual_patches`|`fastly_ngwaf_workspace_virtual_patch`|

The resources whose names gained a `workspace` element were renamed
to reflect that they apply to a workspace, not the entire account.
`fastly_ngwaf_thresholds` and `fastly_ngwaf_virtual_patches` also
became singular, reflecting that each resource manages a single
threshold or Virtual Patch.

### AI Runtime Control

The AI Runtime Control resources keep their names. Credentials move
into an `authentication` block: `api_key` on
`fastly_ai_runtime_control_provider_connection`, and the computed
`access_token` on `fastly_ai_runtime_control_virtual_key`, which is
now read as `authentication.access_token`. Existing access tokens are
kept in state when you upgrade.

Virtual keys no longer take `model`, and the
`fastly_ai_runtime_control_virtual_keys` data source no longer filters
by it or returns it. In that data source, `rpm_limit`, `tpm_limit`,
and unset timestamps are null rather than `0` or `""`.

### Resources and Data Sources Not Available

Some resources and data sources from the legacy provider have no
counterpart in this provider.

|Legacy resource or data source|Status|
|---|---|
|`fastly_user`|Not available|
|`fastly_service_authorization`|Not available|
|`logging_logentries` block of `fastly_service_vcl`|Not available|

`fastly_user` is not available because user management through the
Fastly API is no longer offered to all customers, so it can't be
supported reliably in Terraform. `fastly_service_authorization` grants
a user access to a service, so it isn't available either. Manage users
and their service access in the Fastly Control Panel.

The `logging_logentries` block has no equivalent in this provider. A
configuration that uses it must remove the block before moving to
`fastly_service_cdn_auto`.
