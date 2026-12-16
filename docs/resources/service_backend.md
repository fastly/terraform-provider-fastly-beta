---
page_title: "fastly_service_backend Resource - fastly"
subcategory: ""
description: |-
  Fastly service backend resource. Writes directly to the specified writable service version.
---

# fastly_service_backend (Resource)

Fastly service backend resource. Writes directly to the specified writable service version.

This resource is part of the explicit/default first-class resource family. It
manages a backend on the configured service version. It does not clone, activate,
or stage service versions.

## Example Usage

```terraform
resource "fastly_service_backend" "origin" {
  service_id = fastly_service_cdn.example.id
  version    = 1
  name       = "origin"

  address = "api.example.com"
  port    = 443
  use_ssl = true
}
```

### IAM authentication

```terraform
resource "fastly_service_backend" "bucket" {
  service_id = fastly_service_cdn.example.id
  version    = 1
  name       = "bucket"

  address = "example-bucket.s3.us-east-1.amazonaws.com"
  port    = 443
  use_ssl = true

  iam_vendor  = "aws"
  iam_product = "s3"
  iam_region  = "us-east-1"

  authentication = {
    iam_role = "arn:aws:iam::123456789012:role/fastly-origin-access"
  }
}
```

## Schema

### Required

- `address` (String) An IPv4 address, IPv6 address, or hostname for the backend.
- `name` (String) Name for this backend. Must be unique within the service.
- `service_id` (String) Fastly service ID.
- `version` (Number) Writable Fastly service version to modify.

### Optional

- `authentication` (Attributes) IAM credentials used to authenticate to this backend. (see [below for nested schema](#nestedatt--authentication))
- `auto_loadbalance` (Boolean) Whether this backend should be included in automatic load balancing. CDN services only. Default `false`.
- `between_bytes_timeout` (Number) How long to wait between bytes in milliseconds. Default `10000`.
- `comment` (String) Optional comment for the backend.
- `connect_timeout` (Number) How long to wait for a timeout in milliseconds. Default `1000`.
- `first_byte_timeout` (Number) How long to wait for the first byte in milliseconds. Default `15000`.
- `healthcheck` (String) Name of a defined healthcheck to assign to this backend.
- `iam_product` (String) Product element used in the IAM signature, for example `s3`.
- `iam_region` (String) Region used for IAM signing and access, for example `us-east-1`.
- `iam_vendor` (String) Storage vendor used for IAM authentication to this backend. Setting it enables IAM authentication, and the other IAM attributes require it. Valid values are `aws`.
- `keepalive_time` (Number) How long in seconds to keep a persistent connection to the backend between requests.
- `max_conn` (Number) Maximum number of connections for this backend. Default `200`.
- `max_lifetime` (Number) Maximum time from creation, in milliseconds, that a pooled HTTP keepalive connection is eligible for reuse. `0` is treated as unlimited.
- `max_tls_version` (String) Maximum allowed TLS version on SSL connections to this backend.
- `max_use` (Number) Maximum number of requests allowed over a single pooled HTTP keepalive connection. `0` is treated as unlimited.
- `min_tls_version` (String) Minimum allowed TLS version on SSL connections to this backend.
- `override_host` (String) Hostname to override the Host header.
- `port` (Number) The port number on which the backend responds. Default `80`.
- `prefer_ipv6` (Boolean) Prefer IPv6 connections to origins for hostname backends. Default `false` for CDN services.
- `request_condition` (String) Name of a request condition which, if met, selects this backend.
- `share_key` (String) Value that, when shared across backends, enables those backends to share the same health check.
- `shield` (String) POP of the shield designated to reduce inbound load.
- `ssl_ca_cert` (String) CA certificate attached to origin.
- `ssl_cert_hostname` (String) Hostname used for certificate validation. Does not affect SNI.
- `ssl_check_cert` (Boolean) Whether to strictly check SSL certificates. Default `true`.
- `ssl_ciphers` (String) Cipher list for TLS connections to this backend.
- `ssl_client_cert` (String) Client certificate used when connecting to the backend. This is a public certificate and is not marked sensitive; the matching private key belongs in `ssl_client_secrets`.
- `ssl_client_secrets` (Attributes) Sensitive client key value used when connecting to the backend. (see [below for nested schema](#nestedatt--ssl_client_secrets))
- `ssl_enable_pq_kex` (String) Whether to offer post-quantum key exchange for TLS 1.3 connections to this backend. One of `true`, `false`, or `default`. `default` follows the platform default. Default `default`. CDN services only.
- `ssl_sni_hostname` (String) Hostname used for SNI in the TLS handshake.
- `use_ssl` (Boolean) Whether to use SSL to reach the backend. Default `false`.
- `weight` (Number) Portion of traffic to send to this backend. Default `100`.

### Read-Only

- `id` (String) Terraform resource identifier.

<a id="nestedatt--authentication"></a>
### Nested Schema for `authentication`

Required:

- `iam_role` (String) Fully qualified role supplied by the storage vendor, for example an AWS role ARN.

Optional:

- `iam_external_id` (String, Sensitive) External ID to match when the role's trust policy requires one. Valid values are your customer ID, the service ID, or `<customer_id>-<service_id>`. Your customer ID is used when this is not set.


<a id="nestedatt--ssl_client_secrets"></a>
### Nested Schema for `ssl_client_secrets`

Optional:

- `ssl_client_key` (String, Sensitive) Client key used when connecting to the backend.

## Import

`fastly_service_backend` has a stable Framework identity of `service_id + name`.
The `version` argument is not part of the stable identity because explicit
resources can move the same logical backend from one service version to another.

For import-from-scratch with the Terraform CLI, include the service version in
the import ID so the provider can read the backend and
populate full state:

```shell
terraform import fastly_service_backend.origin SERVICE_ID/VERSION/BACKEND_NAME
```

Example:

```shell
terraform import fastly_service_backend.origin SU1Z0isxPaozGVKXdv0eY/3/origin
```

You can also use Terraform's identity-based import flow with the stable identity
fields. The resource configuration must still provide the `version` argument
because the provider needs a service version to read the backend from Fastly:

```terraform
resource "fastly_service_backend" "origin" {
  service_id = "SU1Z0isxPaozGVKXdv0eY"
  version    = 3
  name       = "origin"

  address = "api.example.com"
  port    = 443
}

import {
  to = fastly_service_backend.origin

  identity = {
    service_id = "SU1Z0isxPaozGVKXdv0eY"
    name       = "origin"
  }
}
```

## Version lifecycle

This resource does not clone, activate, or stage service versions. Use explicit
service-version lifecycle actions to clone, validate, stage, or activate a
service version.
