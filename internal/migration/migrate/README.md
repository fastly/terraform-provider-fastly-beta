# `fastly-tf-migrate migrate` — preview and explicit write mode

The write mode builds on the read-only migration planner. **Both commands
use the same compatibility-checked, immutable HCL rewrite plan.**

```console
fastly-tf-migrate migrate --dry-run [PATH]
fastly-tf-migrate migrate --write [--backup-dir PATH] [PATH]
```

`PATH` defaults to the current directory. `--dry-run` and `--write` are
mutually exclusive. Without either flag, the command returns a usage error.
Dry-run leaves configuration and Terraform state unchanged. It returns exit
code 0 for a complete, supported preview even when it proposes changes.
All three commands work offline, including for Compute ACL and Config Store entries. They
inspect the configuration and provider lock file without invoking Terraform,
reading state, contacting the backend or calling Fastly.
The initial GA CLI intentionally does not include a CI-specific `--check` mode.

## Migration scope

The write command supports **exactly** the migrations for which the read-only
planner can produce a complete diff:

- Automatic registry rules with `HCLUnchanged` / `StateUnchanged` are no-ops.
- `fastly_service_vcl` becomes `fastly_service_cdn_auto`, with a Terraform
  `moved` block in the same module. The label and meta-arguments (`count`,
  `for_each`, `provider`, `depends_on`, `lifecycle`) are kept, and the single
  `moved` block covers every instance. The provider's `MoveState` carries the
  top-level `default_host`, `default_ttl`, `http3`, `stale_if_error` and
  `stale_if_error_ttl` values into the `settings` block when any differs from
  the API default, so a service that configured none of them gets no `settings`
  block. Lifecycle attributes at their defaults
  (`activate = true`, `stage = false`, an empty or `null` `version_comment`) are
  removed. `activate = false`, `stage = true`, a non-empty `version_comment`, and
  any of these set from a non-literal expression block the whole plan before
  anything is written, even when other services in the project could migrate.
- `fastly_service_compute` becomes `fastly_service_compute_auto`, with a
  Terraform `moved` block in the same module. The provider's
  `MoveState` copies the service ID, `force_destroy` and `reuse`; `activate = false`,
  `stage = true` and other constructs the `_auto` schema cannot represent block
  the whole plan before anything is written.
- Compatible existing nested blocks, comments, `count`, `for_each`, provider
  meta-arguments and unrelated HCL remain unchanged. Supported references in
  their expressions are rewritten using parsed HCL syntax.
- Registry-defined automatic removals, safe block renames and settings
  nesting are compiled using the existing rewrite primitives.
- Local child modules and multiple `.tf` files are planned deterministically.
- Legacy `fastly/fastly` requirements are updated to `>= 20.0.0` without
  changing their provider source address. Missing requirements are added.
- Supported provider arguments are renamed without changing values, aliases,
  provider references, or unrelated providers.
- Literal simple CDN product enablements are split into standalone
  `fastly_service_product_*` resources and Terraform import blocks, using
  the moved CDN Auto service ID. Explicit `false` remains managed as disabled, including `enabled = false` on
  `bot_management`, `ddos_protection` and `ngwaf` (the first plan shows one in-place
  update that fills in the settings; it makes no product API call when the product is
  already disabled in Fastly);
  `null`, empty, and omitted settings do not create product resources.

Any **unsupported** transformation blocks the *entire* plan without writing.
This includes unknown-expression product enablements,
unverified reference transformations, ambiguous/exclusionary provider constraints,
unsupported provider arguments, remote module internals, and the current unsupported
nested object-attribute targets outside the five logging endpoints described below
and computed-only rate-limiter ID. These remain for
the corresponding dedicated migration tickets. The write command does
**not** claim all legacy Fastly configurations are supported.

### Resolving a blocked migration

To keep manual activation (`activate = false`) or staging (`stage = true`),
migrate the service manually using the explicit/default resource family:
`fastly_service_cdn` for VCL or `fastly_service_compute` for Compute.
An expression that leaves the lifecycle unknown blocks automatic conversion.
A resource or import address claimed by multiple migrations must be reconciled
before rewriting, including conflicts with existing state-management blocks.

A source-version blocker can be resolved independently of the lifecycle model.
Use the SDKv2 range reported for the resources in the project. Service moves
and the two standalone domain renames require at least 9.1.0. Compute ACLs
require at least 10.3.0. The dual-model release line starting at 20.0.0,
including its prereleases, cannot serve as a legacy source. Keep the root
lock file from legacy initialization and persist a reviewed refresh-only plan
with SDKv2. If the lock file changes after preview, rerun the CLI.

The offline CLI verifies configuration and the provider selection. Terraform
checks the actual persisted schema and lifecycle during the provider state
move. Review its plan for the expected moves before applying.

## Standalone domain migration

Versionless domain resources migrate together with the services that reference them:

| Legacy resource                 | Target resource              | HCL                         | State                                  |
| ------------------------------- | ---------------------------- | --------------------------- | -------------------------------------- |
| `fastly_domain`                 | `fastly_domain`              | Address kept, no `moved`    | Provider state upgrader (v0 to v1)     |
| `fastly_domain_v1`              | `fastly_domain`              | Renamed, `moved` block      | Provider `MoveState`                   |
| `fastly_domain_v1_service_link` | `fastly_domain_service_link` | Renamed, `moved` block      | Provider `MoveState`                   |
| `fastly_domain_service_link`    | `fastly_domain_service_link` | Unchanged                   | Unchanged                              |

The legacy `domain_id` attribute no longer exists; references to
`fastly_domain.<name>.domain_id` and `fastly_domain_v1.<name>.domain_id`
become `.id`. The provider drops the legacy `domain_id` value and turns an unset `description`
(persisted by SDKv2 as `""`) into null, so no domain is recreated and an omitted
description plans no change. An explicit `description = ""` takes one
empty-description update after migration.
The `id` and `fqdn` outputs are unchanged. An unset `description` or `service_id` reads as
null instead of `""` after migration, so an expression that compares them to `""` must be
checked by hand. Whole-resource
references, other attributes, projections that read `domain_id`, and `moved`, `import` or
`removed` blocks that address a migrating domain block the whole plan before anything
is written.

A module that declares a `fastly_domain_v1` or `fastly_domain_v1_service_link` resource moves to the
target provider requirement even when it has no service, because the legacy provider cannot run the
`moved` block. An unchanged `fastly_domain` updates an existing Fastly provider requirement or block
but never adds one, since the type is shared with the target provider.

**Verification status.** The SDKv2 domain schemas are verified against published
releases 9.1.0 through 10.3.0 by `make test-migration-schemas`. `make test-migration-domains`
is a live test that creates real services and domains in a test account that can create
versionless domains. It migrated state from SDKv2 10.3.0 with a zero-change plan and
no mutating domain or service requests, and left the services' ids and active versions
unchanged. It covers a direct association, omitted and populated descriptions, a
standalone link and both `_v1` renames. A linked domain keeps no description there,
because creating the link leaves the remote description empty.

The deprecated `fastly_domains_v1` data source is not migrated. The target
`fastly_domains` schema and computed `id` differ, so the CLI blocks the whole plan
with a finding instead of renaming it. Replace the data source and its references by
hand, then run the migration again.

## Sensitive nested object transformations

Legacy static CDN and Compute backend `ssl_client_key` attributes are moved
into the target `ssl_client_secrets = { ... }` object. `ssl_client_cert` is
public material and stays a top-level backend attribute.
The writer uses the exact original expression bytes and does not evaluate
them, read referenced files, or resolve variables. Repeated backends are
handled independently, preserving absent fields, explicit `null`, comments,
and supported references. Heredoc contents are copied without reindentation.
An existing target object mixed with legacy attributes, inline layouts
that cannot be separated safely, and dynamic service blocks are rejected.

For example:

```hcl
# Before
backend {
  name = "origin"
  address = var.origin
  ssl_client_cert = file(var.cert_file)
  ssl_client_key = local.client_key
}

# After
backend {
  name = "origin"
  address = var.origin
  ssl_client_cert = file(var.cert_file)
  ssl_client_secrets = {
    ssl_client_key = local.client_key
  }
}
```

Legacy CDN backend `iam_role` and `iam_external_id` attributes move the same
way into `authentication = { ... }`; `iam_vendor`, `iam_product` and
`iam_region` stay top-level. The legacy provider validated none of these, so
statically known values that the target rejects are blocked before writing:
a vendor other than `aws`, an empty string, IAM fields without `iam_vendor`,
`iam_external_id` without `iam_role`, and an existing `authentication`
attribute. Unknown expressions are preserved for target-provider validation.
Legacy Compute backends have no IAM fields.

The reusable `rewrite.NestObject` edit groups flat attributes by destination
and supports renamed object keys. Additional logging mappings must be
reviewed and enabled in the dedicated logging tickets. Standalone
`fastly_tls_private_key` and `fastly_integration` remain explicitly blocked
until their same-name state upgrade prerequisites and precise source schema
mappings are verified. The target TLS private key uses a required
`private_key.pem` object member and the target integration uses a sensitive
`authentication` string map. Both have values that cannot be recovered by
a remote read; rewriting HCL alone is insufficient. NGWAF alert integration
credentials are migrated separately; see the NGWAF section below.

## NGWAF resource migration

Renamed and split legacy NGWAF resources move to their dedicated resource
types, each with a module-local `moved` block. The provider moves the state
without changing the remote object; the first refresh rebuilds it from the API.

| Legacy | Target |
| --- | --- |
| `fastly_ngwaf_account_list`, `fastly_ngwaf_workspace_list` | `fastly_ngwaf_[workspace_]<type>_list`, selected by `type` |
| `fastly_ngwaf_account_rule` | `fastly_ngwaf_request_rule` or `fastly_ngwaf_signal_rule`, selected by `type` |
| `fastly_ngwaf_workspace_rule` | `fastly_ngwaf_workspace_{request,signal,rate_limit,templated_signal}_rule`, selected by `type` |
| `fastly_ngwaf_account_signal` | `fastly_ngwaf_signal` |
| `fastly_ngwaf_redaction` | `fastly_ngwaf_workspace_redaction` |
| `fastly_ngwaf_thresholds` | `fastly_ngwaf_workspace_threshold` |
| `fastly_ngwaf_virtual_patches` | `fastly_ngwaf_workspace_virtual_patch` (`action` becomes `mode`) |
| `fastly_ngwaf_alert_<kind>_integration` | `fastly_ngwaf_workspace_alert_<kind>_integration` |

The writer removes what the target type no longer has: the `type`
discriminator; `request_logging` on signal, rate limit and templated signal
rules; `action.type` on signal and templated signal rules; the required
empty `description` on templated signal rules; and `applies_to` on account
signals, which always apply to every workspace. Alert credentials (`key`,
`webhook`, or mailing-list `address`) move into `authentication = { ... }`,
keeping the original expressions. `fastly_ngwaf_workspace` and
`fastly_ngwaf_workspace_signal` keep their names and are not changed.

References are rewritten to the selected target, including `.action` to
`.mode` and alert credentials to `.authentication.<name>`. The following block
the migration before any write:

- a `type` that is not a literal, so the target cannot be selected statically;
- a signal rule `action.type` other than `exclude_signal`, a templated signal
  rule `action.type` other than `templated_signal`, or a templated signal
  `description` other than `""`, since the target cannot represent them;
- `dynamic "action"` blocks on signal or templated signal rules;
- `rate_limit` on a request, signal or templated signal rule;
- a literal `action.type` the selected rule type does not accept, such as
  `exclude_signal` on a request rule;
- an action that omits or leaves empty a field its type requires, such as
  `signal`, or sets a field its type does not accept, such as `redirect_url`
  on an `allow` action. Signal and account rule actions have no
  `redirect_url` or `response_code` at all, so setting either blocks the
  migration even when the value is `null`;
- references to outputs a target drops, such as `type` or account-list and
  account-signal `applies_to`, and indexed account-rule `applies_to`, which
  is now a set.

The target schemas validate some values more strictly than the legacy
provider, such as list name lengths, signal name characters and condition
fields. The migrator does not repeat those checks: `terraform validate` and
`terraform plan` report them before any remote change.

`make test-migration-ngwaf` is an opt-in live test that creates one object for
each of the 28 targets with an exact legacy release, migrates them with the
CLI, and requires state-only moves, no NGWAF write requests, unchanged IDs and
a final no-op plan. It needs an account entitled to Next-Gen WAF and creates
account-wide lists, rules and a signal.

The CLI does not resolve or inspect remote state. Backend TLS migration
must be checked with Terraform's migration plan: the existing state movers
retain service identity and `Read` reconstructs backend fields from Fastly.
Never apply a migration-only plan that proposes backend changes. The
opt-in `make test-migration-backend-tls` exercise uses freshly generated
test certificates and keys and checks exact legacy and target TLS state,
stable service/consumer identities, no-op plans and no mutating API calls.

## AI Runtime Control resource migration

`fastly_ai_runtime_control_provider_connection` and
`fastly_ai_runtime_control_virtual_key` keep their type names, so the writer
edits them in place and adds no `moved` block. The provider upgrades the
legacy state on the next plan, keeping the virtual key access token, which
can't be retrieved again.

- `api_key` moves into `authentication = { api_key = ... }`. The IAM credential
  fields added in 10.6.0 (`customer_role_arn`, `pool_id`, `workload_provider_id`,
  `service_account_email`, `project_id`, `project_number`) move into the same
  object. `auth_type` and `region` stay at the top level.
- `model` is removed from virtual keys.
- References to `access_token` become `authentication.access_token`.

References to `model`, `rpm_limit`, or `tpm_limit` block the plan: `model` no
longer exists, and an unset legacy limit is `0` but reads as null. A
`fastly_ai_runtime_control_virtual_keys` data source that sets `model` also
blocks the plan, because dropping the filter would return more keys.

## Other resources that keep their type names

The provider upgrades SDKv2 state for these resources in place on the next
plan, keeping values that can't be read back from the API. The first plan can
show an in-place update with no attribute changes for `fastly_tsig_key` and
`fastly_integration`: it only changes which values are marked sensitive and
changes nothing in Fastly.

| Resource | State upgrade | Configuration |
| --- | --- | --- |
| `fastly_object_storage_access_keys` | `secret_key` moves into `authentication` | Unchanged. References to `secret_key` block the plan. |
| `fastly_tsig_key` | `secret` becomes `secret = { value = ... }` | Manual: the plan stops with the change to make. |
| `fastly_tls_private_key` | `key_pem` becomes `private_key = { pem = ... }` | Manual |
| `fastly_custom_dashboard` | Each item's `id` also becomes its `key` | Manual: rename item `id` to `key` and remove `visualization.type`. |
| `fastly_integration` | Secret `config` entries move into `authentication` | Manual |

For `fastly_integration`, only the known non-secret entries stay in `config`:
`site` (Datadog), `baseurl`, `username`, `projectkey` and `issuetype` (Jira),
`address` (mailing list) and `account` (New Relic). Every other entry moves to
`authentication`, so an unrecognized secret is never shown in plan output.

The explicit `fastly_service_compute` resource rejects SDKv2
`fastly_service_compute` state, because the SDKv2 resource managed the whole
service configuration. Migrate it to `fastly_service_compute_auto`, or remove
it from state and import it by service ID to manage only the service.

## Logging TLS and mixed authentication migration

The five static logging blocks below retain their names in CDN Auto and
Compute Auto. The shared object writer moves only reviewed legacy fields:

| Legacy block | Target `tls` members | Target `authentication` members |
| --- | --- | --- |
| `logging_https` | `ca_cert`, `client_cert`, `client_key`, `hostname` | None; `header_name` / `header_value` stay flat |
| `logging_elasticsearch` | Same | `user`, `password` |
| `logging_kafka` | Same | `user`, `password` |
| `logging_splunk` | Same | `token` |
| `logging_syslog` | Same | `token` |

For example, `tls_client_key = trimspace(file(var.key))` becomes
`tls = { client_key = trimspace(file(var.key)) }`, without evaluating the
expression. Other fields, endpoint names, response conditions, and explicit
format/placement expressions are retained. Repeated endpoints are processed
independently. Unknown legacy fields, existing target objects/blocks, and
unsupported shapes block the entire plan. The raw HCL preview is withheld
for any of these logging blocks, including flat HTTPS header credentials.

**Defaults and limits.** VCL omitted or literal-null `format` is pinned to
the production SDKv2 source default (including Splunk's distinct format);
that prevents a difference in default string formatting from causing a
migration-only update. Explicit expressions are preserved; if a format
expression resolves to null, check the effective default manually. Historical
schema fixtures establish value types, not historical default values.
Compute has no VCL format, placement or response-condition fields.
State moves copy only names and gzip-level hints for every logging endpoint
with a `gzip_level` (HTTPS, FTP, SFTP, Fastly Object Storage and the storage
endpoints). This tells the API's zero apart from the unset `-1` sentinel, and
keeps `-1` when a codec makes the API choose its own level. Explicit
legacy `gzip_level = -1`, incompatible compression combinations, unsupported
literal Kafka options, blank/unsupported VCL options, and literal non-HTTPS
Elasticsearch URLs are rejected. Omit the gzip sentinel rather than setting
it explicitly. Splunk request limits are target-only and are not introduced
into migrated HCL; any nonzero remote limits need review. Existing Splunk and
Syslog environment-based TLS defaults and Splunk token fallback remain in
the provider. Use the same environment at migration time. Unknown expressions
are not evaluated by the CLI and must be validated by Terraform.

**Verification and safety.** The provider refreshes endpoint configuration
and credentials from the API; the legacy provider also reads these fields.
That does not prove every account/endpoint returns unredacted values. Do not
apply a migration plan containing a service or logging update, replacement
or other managed-resource change. Investigate any masked/missing value or
default mismatch before proceeding. The new `make test-migration-logging-tls-config`
target validates synthetic migrated configurations with the local provider
and no API calls. See `scripts/test-migration-logging-tls/README.md`.
This configuration-only validation does not exercise receiver-backed migration
for any of the five logging endpoint types. The existing VCL, Compute, backend
TLS and reference live regression tests do not establish live logging credential
preservation.
For a real migration, independently verify endpoint and credential state
and reject any infrastructure-changing Terraform plan. Compute shares
the HCL and HTTPS state hint implementation, but needs separate live
logging verification.

## Storage/cloud logging credential migration

The automatic VCL/CDN Auto and Compute/Compute Auto service rewrite supports
these reviewed SDKv2 flat credential routes:

| Legacy block | Target `authentication` members |
| --- | --- |
| `logging_s3` | `s3_access_key` -> `access_key`, `s3_secret_key` -> `secret_key`, `s3_iam_role` -> `iam_role` |
| `logging_gcs` | `account_name`, `user` -> `email`, `secret_key` |
| `logging_bigquery` | `account_name`, `email`, `secret_key` |
| `logging_blobstorage` | `account_name`, `sas_token` |
| `logging_cloudfiles` | `user`, `access_key` |
| `logging_digitalocean` | `access_key`, `secret_key` |
| `logging_openstack` | `user`, `access_key` |
| `logging_googlepubsub` | `account_name`, `user` -> `email`, `secret_key` |
| `logging_kinesis` | `access_key`, `secret_key`, `iam_role` |

Only exact automatic compatibility-registry rules are applied. The migration
preserves the source expression bytes and other configured fields, including
paths, buckets, topics, regions, formats, compression and response conditions.
It will not read variables, evaluate files, retrieve credentials or rewrite
external infrastructure. As with TLS logging, previews containing any of
these endpoint types withhold HCL diffs.

The analyzer blocks unknown or target-only flat fields, mixed legacy/target
authentication objects, conflicting IAM-role/key and Google account/email
authentication modes, incomplete Kinesis key pairs (Kinesis has no per-field
environment fallback), explicit `gzip_level = -1`, conflicting codec/level
settings and known invalid compression or placement. Unresolved expressions
are never interpreted as credentials; configurations with unresolved
mutually exclusive options must be made unambiguous before migration.
S3, GCS, BigQuery, Azure Blob Storage and Pub/Sub may mix explicit credentials
with their supported environment fallbacks. The migrator cannot verify
environment values: target-provider validation and a zero-change plan are
still required.
VCL format omission pins the exact SDKv2 default for all nine storage
endpoints; BigQuery uses its distinct format (timestamp without %z).
Explicit format expressions remain unchanged.
For S3 and Cloud Files in both VCL and Compute, omitted or literal-null
`message_type` is pinned to the legacy SDKv2 default `"classic"` because
the Framework provider defaults these two endpoints to `"blank"`.
Explicit message-type expressions and values are preserved.
The target provider also represents *absent* backend TLS client credentials
as a null optional `ssl_client_secrets` object rather than an object holding an
empty key; any nonempty API-returned key remains in state, and the top-level
`ssl_client_cert` is always kept.
BigQuery's omitted or null VCL format is pinned to its verified SDKv2
default. The target exposes a defaulted BigQuery `format_version` which
the legacy schema did not: review this extra default for your actual
endpoint before applying.

`make test-migration-logging-storage-config` exercises golden HCL rewrites and
Terraform target-provider validation in disposable test directories without
accessing Fastly. This does **not** establish live API credential
reconstruction or an infrastructure no-op. The legacy service state mover
retains ID/lifecycle controls and some logging hints, but does not copy all
storage/cloud logging credentials into target state; they must be safely
reconstructed by target refresh. API masking/redaction behavior varies by
endpoint and is **not verified** by the configuration-only tests.

Before migrating any real service, privately compare legacy and target
endpoint state, credentials, service ID and active version and require a
zero-action migration plan followed by a no-op plan. If the API redacts
credentials or the plan proposes a managed-resource update, replacement,
create or destroy, do **not** apply. See
`scripts/test-migration-logging-storage/README.md` for the opt-in S3
migration acceptance tests on CDN and Compute (`make
test-migration-logging-storage-live`) using public go-fastly dummy S3
credentials. These verify real Fastly endpoint/state moves, **not**
delivery to an S3 receiver. The harness is not executed by the offline
suite, and receiver-backed coverage of other endpoint types still requires
test-owned destinations.

## Traffic-management blocks and block order

`condition`, `healthcheck`, `header`, `gzip`, `cache_setting`,
`request_setting`, `response_object` and `director` keep their names and
cross-block references. The writer changes only these literal values:

| Block | Change |
| --- | --- |
| `director` | `type` 1, 3 and 4 become `"random"`, `"hash"` and `"client"` |
| `cache_setting` | `action` is converted to lowercase; `action = ""` and `cache_condition = ""` are removed |
| `request_setting` | `action` and `xff` are converted to lowercase; `""` values are removed |
| `gzip` | `cache_condition = ""` is removed, and so are `content_types` and `extensions` when they are `[]` or a constant expression that evaluates to an empty list |
| `response_object` | `content_type = ""` is removed |

The legacy provider converted `action` and `xff` to lowercase before sending
them, so the API already stores the lowercase value. The target reads an empty
condition or content type back as unset, so leaving `""` in place would fail
the first apply. A literal value the target cannot represent, such as director
`type = 2` or `cache_setting.action = "lookup"`, blocks the plan and the
finding lists the accepted values. Other director expressions are kept for
Terraform to check. An `action` or `xff` set from a variable or other
expression is wrapped as `var.x == null || var.x == "" ? null : lower(var.x)`,
so values the legacy provider accepted in any case, and `""`, still pass the
target's validation. Other attributes in the table that are set from an
expression are wrapped so `""` resolves to null. The
legacy provider sent an empty gzip list the same way as an omitted one, and
the target reads both back as null. A gzip list set from an expression is
wrapped so it resolves to null when empty.

**Expect blocks to move.** The legacy provider stored these nested blocks as
sets; the target stores them as lists sorted by name. Each repeated block type
in a VCL service, including `backend`, `domain` and logging blocks, is
reordered by `name`. Comments move with their blocks, and blocks of other
types stay where they are. Each repeated block needs a quoted, unique `name`,
otherwise the plan is blocked. The state mover keeps each gzip name and
whether its `content_types` and `extensions` were omitted, so the API's
default lists do not appear as a change on the first refresh.

`make test-migration-traffic` is an opt-in live test that requires an
unchanged service ID, active version and traffic configuration, and a final
no-op plan.

## Remaining VCL logging endpoints and FOS (CDTOOL-1925)

The VCL-07 migration provides reviewed HCL authentication rewrites and
legacy format defaults for 14 logging endpoints, including SDKv2 10.3.0
`logging_fos`. Sumo Logic also pins its legacy `message_type = "classic"`.
`logging_logentries` remains unsupported.

The same 14 endpoints migrate automatically in Compute services. Credentials
move into `authentication` as they do for VCL, and Compute has no log format
to pin. For `logging_newrelicotlp`, `format`, `format_version`, `placement`
and `response_condition`, which had no Compute effect, are removed whatever
their values. The other Compute endpoints never accepted these fields, so
the CLI rejects them there.

See [LOGGING_ENDPOINT_COVERAGE.md](LOGGING_ENDPOINT_COVERAGE.md) for the
complete 29-type inventory, prerequisites, offline and live verification
commands, and untested/entitlement-dependent scenarios. **Never apply**
a migration plan proposing a remote Fastly service or endpoint change.

## Nested CDN ACLs and dictionaries

The `fastly_service_vcl` to `fastly_service_cdn_auto` move keeps nested
`acl` and `dictionary` blocks on the service. Use a clean, refreshed SDKv2
plan before migrating. The CLI works offline and sorts multiple blocks of
each kind by name. Refer to IDs by name so the old set order cannot affect
which container is selected.

```hcl
output "acl_ids" {
  value = { for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }
}
output "dictionary_ids" {
  value = { for d in fastly_service_vcl.demo.dictionary : d.name => d.dictionary_id }
}
```

The CLI rewrites the service references. The provider carries each container's
ID and `force_destroy` setting through the move and checks the IDs, names and
dictionary `write_only` settings against Fastly on the first refresh. If they
differ, stop and investigate the legacy service and active version. Review the
target plan for the service move, unchanged outputs and zero remote changes.

The service move preserves the ACL and dictionary containers. For a separate
`fastly_service_acl_entries` resource, see [CDN ACL entries](#cdn-acl-entries).
For same-address dictionary item upgrades, see [CDN dictionary items](#cdn-dictionary-items).

Run `make test-migration-cdn-containers-config` with Go, Terraform and jq for
the offline fixture and local HTTPS test. With `FASTLY_API_TOKEN` for an
isolated account, `make test-migration-cdn-containers-live` creates and
destroys a test service. It populates an ACL and a readable dictionary via
the API during setup, then checks the migration trace and compares members,
container identities, outputs and the active service version.

## Terraform reference rewriting

References are resolved against **enabled resource conversions in the same
source module**, never by textual search and replacement. Local module call
labels, module instance selectors, resource labels, provider aliases and
`providers` mappings are retained. A resource-level `moved` block in the
declaring module covers its `count` or `for_each` instances.

For example:

```hcl
# Before
output "service_ids" {
  value = fastly_service_vcl.demo[*].id
}
# After
output "service_ids" {
  value = fastly_service_cdn_auto.demo[*].id
}
```

The writer handles direct verified scalar outputs (including `id` and
`active_version`), static and dynamic instance indexes, splats, interpolation,
function arguments, conditional expressions, direct scalar instance
comprehensions, and dependency references. It also handles `self` and verified
relative `ignore_changes` paths. It preserves literal strings, comments and
lexically scoped `for` and `dynamic` iterators. It does not rewrite module
output names when the output declaration itself is migrated.

Legacy nested ACL, dictionary, dynamic snippet and rate-limiter collections
can be consumed by order-independent `{for item in collection : item.name =>
item.<identity>}` maps when the corresponding block rule is automatic. This
includes the `dynamicsnippet` block rename and the read-only rate-limiter ID
rename where the registry authorizes it. Other collection projections, numeric
positions into former sets, whole resource values and arbitrary nested output
paths require explicit semantic evidence.

For `fastly_service_dynamic_snippet_content`, the CLI also recognizes the
SDKv2 `for_each` example keyed by snippet name, optionally filtered by
`s.name == "literal"`, with `snippet_id = each.value.snippet_id`. The
content resource retains its instance keys and `manage_snippets` setting.
A legacy dynamic snippet with configured inline content and a separate
potential writer for the same snippet blocks migration. Assign the content
to one owner or select distinct snippets by service and name.

Run `make test-migration-snippets-config` for local schema validation.
With custom VCL enabled on an isolated Fastly test account, set
`FASTLY_API_TOKEN` and run `make test-migration-snippets` to exercise
the state move and compare the active version, VCL sources, snippet IDs
and versionless content before and after migration.

The following are deliberately blocked before any write:

- Removed lifecycle outputs without a verified equivalent.
- CDN `settings` output references (`default_host`, `default_ttl`, `http3`,
  `stale_if_error`, `stale_if_error_ttl`) when the legacy service does not
  configure any of those settings, or configures them only as `null`: the
  migrated service has no `settings` block to read from. When at least one is
  configured, references are rewritten to `settings[0].<attribute>`; splat
  references remain blocked. A setting written at its default value counts as
  configured, but state cannot show that, so the first plan makes one in-place
  update that adds the `settings` block.
- Conflicting or indexed pre-existing moves, imports/removals targeting a
  migrated address, and possibly conflicting module-qualified state addresses.
  An exact existing module-local whole-resource move is preserved.
- Out-of-root or symlinked module sources, override files, JSON configuration,
  and unverified remote module contents.

Known mappings do not enable a blocked resource. Standalone domain upgrades
and legacy ACL-entry/dictionary-item resource migrations retain their existing
provider prerequisites. Their supported service-reference expressions use the
same writer when those resource conversions are enabled by their own tickets.

Both analysis and planning inspect references, and the final rendered HCL is
checked again before a write is offered. Newly added Terraform files invalidate
a prepared write. Run the CLI against a stable working tree and inspect
Terraform's actual plan before applying.

`make test-migration-references` is an opt-in live regression scenario with a
local module instance, aliased provider, counted VCL service, keyed Compute
service, cross-file references and a Terraform-managed consumer. It pins the
legacy provider using `LEGACY_PROVIDER_VERSION` (default `10.3.0`), checks exact
instance moves, no managed-resource changes, unchanged outputs and final no-op,
and destroys the two test services. Use an isolated Fastly test account.

## Legacy provider prerequisites

Before migrating `fastly_service_vcl`, prepare the project as follows. The same
check runs for `analyze`, `migrate --dry-run` and `migrate --write`.

1. Use legacy `fastly/fastly` **`>= 9.1.0, < 20.0.0`**. 9.1.0 is the first
   release that writes the supported `fastly_service_vcl` state schema 1;
   20.0.0 is the first release of the dual-model provider, which is the
   migration target, not a source.
2. Run `terraform init` with the legacy provider and keep the resulting
   `.terraform.lock.hcl` in the project root. If your lockfile selects a version
   below 9.1.0, constrain the provider to `>= 9.1.0, < 20.0.0` in
   `required_providers` and run `terraform init -upgrade` yourself to select a
   supported release. The migration CLI never installs or upgrades the provider
   for you. Do not rely on a loose range such as `~> 9.0`, which can
   allow older releases.
3. Run `terraform apply -refresh-only` with that provider so the state is
   persisted at schema 1.
4. Run `fastly-tf-migrate analyze`, review `migrate --dry-run`, then
   `migrate --write`. The CLI rewrites supported requirements to
   `fastly/fastly >= 20.0.0` together with the service configuration.
5. After reviewing the output, run `terraform init -upgrade` yourself to select
   the GA provider, then review `terraform plan` before any apply.

The lockfile records the selected release only. It is **not** evidence of which
provider version last wrote the state. If the lockfile is missing, malformed, or
selects a release outside that range, the check blocks with exit code 3 and no diff or
files are written. See `docs/design/source-provider-version-compatibility.md`.

## GA provider requirement and configuration migration

The first production dual-model release is **`fastly/fastly` v20.0.0**;
the old SDKv2 implementation is renamed to `fastly/fastly-legacy`.
The CLI preserves existing `source = "fastly/fastly"` addresses and
replaces supported legacy version constraints such as `~> 9.0` with
`>= 20.0.0`. Requirements in local child modules are updated separately.
Missing `required_providers.fastly` declarations are inserted in the
corresponding module (or its generated `migration.tf`).

For each `provider "fastly"` block, including aliases, the CLI renames:
`api_key` to `api_token`, and **literal absolute HTTPS**
`base_url` to `api_endpoint`. Value expressions and comments are preserved.
A dynamic or HTTP `base_url`, conflicting old/new attributes, unknown
arguments, and legacy-only `force_http2`/`no_auth` arguments block the
entire preview/write. Explicit provider-version exclusions and already
GA-only constraints with user restrictions require manual review rather
than silently discarding those restrictions.

**Environment variables:** SDKv2 `FASTLY_API_KEY` is **not** consumed by
the new provider: move credentials to `FASTLY_API_TOKEN` yourself.
`FASTLY_API_URL` is unchanged. The CLI cannot update shell/CI secrets.
`api_token` expressions are not interpreted. Review aliases and module
provider mappings in the generated diff.

The CLI does not modify
`.terraform.lock.hcl` or Terraform state. Keep a recovery copy of state,
review the diff, install the GA provider with `terraform init -upgrade`,
and verify the resulting `terraform plan` before applying changes.

## Simple product enablement migration

For legacy VCL services, the migrator splits statically known
`product_enablement` booleans into standalone versionless resources.
Supported products are Brotli Compression, Image Optimizer, Origin Inspector,
Domain Inspector, WebSockets, Log Explorer & Insights, and API Discovery.
Configurable products are split too: Bot Management (`enabled`, `contentguard`),
DDoS Protection (`enabled`, `mode`) and NGWAF (`enabled`, `workspace_id`,
`traffic_ramp`) must use literal values, which are copied into the generated
resource and adopted by import. Compute service migration remains blocked until
its separate prerequisites are met.

For example:

```hcl
# Legacy VCL service contains product_enablement { domain_inspector = true }
# After migration, the service is fastly_service_cdn_auto.demo, and
# migration.tf contains:
resource "fastly_service_product_domain_inspector" "demo" {
  service_id = fastly_service_cdn_auto.demo.id
  enabled    = true
}

import {
  to = fastly_service_product_domain_inspector.demo
  id = fastly_service_cdn_auto.demo.id
}
```

The import ID is the existing Fastly service ID. The CLI writes HCL offline.
Terraform resolves the ID when planning against the selected backend and
workspace. This works with local and remote state. Backend access, Fastly
credentials, and a refreshed existing service are required for the Terraform
plan. No state export, service-name lookup, or additional migrator flag is
required. Remote module source code is outside the CLI's inspection scope.

Products stay beside their service and inherit its provider selection. Imports
always go in the root module. Local child modules expose only the necessary
service IDs through generated outputs. Intermediate modules forward those
outputs where needed. Run the CLI from the consuming root and review all
workspaces that share these files. If another root uses a rewritten module,
prepare equivalent imports for its module addresses before applying there.

Terraform added singleton imports in 1.5 and indexed imports in 1.7. The
accompanying service move across resource types requires Terraform 1.8+.
When generating indexed imports the CLI declares this minimum in the root
`migration.tf`. Existing Terraform CLI constraints also apply. Products follow the
same instance indices or keys as the service. Keys and existing IDs must be
known during the Terraform plan. Repeated **module calls** require statically
enumerable indices (a constant count, literal map keys, or a set of constant
strings). The CLI emits a concrete module address to avoid a dependency cycle
with the products being imported. It blocks an unresolved module path or more
than 4,096 module instance expansions per product before writing. Each step
through a module instance counts, including intermediate steps on paths with
a zero-instance ancestor.

Check that every planned import has the intended service ID, resource address
and provider alias. If a service is missing from the selected backend or an ID
is unknown, stop and verify the workspace and source state before applying.
Keep the import blocks until every affected workspace has completed adoption.
Afterwards the migration-only imports and helper outputs can be removed together
before changing the service or module instance keys.

`false` on a simple product, or `enabled = false` on Bot Management, DDoS
Protection or NGWAF, generates a managed standalone product with
`enabled = false`. A disabled configurable product's settings are not read back
on import, so the first plan shows one in-place update that fills in
`contentguard`, `mode` or `workspace_id`. When the product is already disabled in
Fastly that update is state-only: the resource skips the disable call. If the
live product is enabled, the update still disables it, so each generated disabled
product carries a comment, and the dry-run and write reports list a `WARNING`,
asking you to check that the first plan does not show
`enabled` changing from `true` to `false`.
`null`, empty aggregate blocks, and omitted product fields generate no
product resource. Unknown boolean expressions, existing resource/import collisions, comments that would be
discarded from the legacy aggregate, and unsupported products or non-literal
product settings block migration without a partial diff or write.

**Critical:** The CLI does not read the actual product status or import the
product into Terraform state. After GA provider v20.0.0 is available and the
legacy state-schema prerequisite is satisfied, review the generated HCL,
run `terraform init -upgrade` yourself and inspect `terraform plan`.
The import expression must evaluate to the already-existing service ID at plan
time. Do **not** apply if Terraform proposes to create, re-enable, disable,
delete or replace the service or product unexpectedly. Live adoption and no-op
plan behavior require end-to-end acceptance testing; offline rewrite tests alone
cannot prove them.

## Write safety and backups

When `--write` is requested:

1. Run the same analysis and completeness checks as `--dry-run`.
2. Print the deterministic preview. Recognized sensitive configurations use
   a source-free preview with resource moves, files and compatibility actions
   instead of a raw HCL diff. Any preview output error stops the command
   before creating backups or touching Terraform files.
3. Acquire a per-project exclusive lock and reject unfinished backups from
   earlier interrupted runs.
4. Verify that all inspected `.tf` files still match the analyzer's snapshot.
5. Save every original file (mode `0600`) and a JSON manifest in a private,
   persistent backup directory **outside the Terraform root**. The manifest
   also identifies newly created files, original modes and SHA-256 checksums.
6. Apply the *same* immutable rewrite plan, with per-file staging, snapshot
   validation and best-effort rollback provided by the rewrite engine.
7. Mark the recovery manifest as `applied`, or `rolled-back` /
   `recovery-required` if a write fails.

The default backup root is `~/.fastly-tf-migrate`. To select another location,
pass `--backup-dir /private/location` (must be outside the Terraform tree and
not accessible to group/other users on Unix). Backups are kept until the user
deletes them; they can contain sensitive Terraform configuration.

The manifest is stored at
`<backup-root>/backups/<sha256-of-canonical-project-root>/backup-*/manifest.json`.
It records the root path, status, original/proposed hashes and paths. Copies of
existing originals live under `originals/<module-relative-path>`.
For files that were **created**, the manifest sets `"existed": false`.

### Recovery after interruption

**No multi-file HCL rewrite can be completely atomic on an ordinary
filesystem.** A process kill, crash, or power failure can leave some files
replaced and others unchanged. On an ordinary failure, the rewrite engine
attempts to roll back; persistent backups are the recovery fallback.
The write mode does **not** guarantee all-or-nothing replacement during a hard
crash, and does not automatically restore files that might have been edited
by another process.

If interrupted, stop other Terraform tooling, inspect the recorded
`manifest.json`, restore existing files from `originals/` (and their original
permissions as recorded in `mode`), and remove *only* newly created files
identified by the manifest **after checking their SHA-256**. Compare the full
Terraform directory to the pre-migration state. Only after reconciling the
files and confirming no migrator is still running should you resolve the
unfinished manifest/lock and re-run preflight. Never blindly remove a lock
or overwrite changed files. Keep the backup until a reviewed `terraform plan`
confirms the desired outcome.

The migrator never runs Terraform. Terraform performs state changes when
you apply the reviewed target plan.
Always review provider version, state migration prerequisites and the final
Terraform plan before applying.

## Exit codes

| Code | Meaning |
| ---- | ------- |
| `0` | Completed preview or write, including no-op |
| `1` | I/O, backup, write, or internal failure |
| `2` | Invalid arguments / flag combination |
| `3` | Preflight blockers or incomplete transformation coverage |

The golden migration fixtures use actual supported Fastly schema fields;
generic HCL editing primitives are tested separately in
`internal/migration/rewrite`.

**Security:** For recognized sensitive fields anywhere in the analyzed module
tree, both dry-run and write previews withhold all source diffs, including
unchanged context and other files where values could be repeated. The preview
still reports file paths, moves and compatibility actions. This is a
conservative schema/name-based policy, not an arbitrary-secret detector:
ordinary non-sensitive previews can still contain user-supplied literals in
unrecognized fields. Do not publish raw HCL, state, plans or recovery backups.
Backups contain original unredacted HCL, are private outside the repository
and remain until manually removed. Existing source file permissions are
preserved.

Compute ACL prefixes are also protected. An inline entries map with members,
a variable with a default, or an expression that may expose prefixes hides
the source diff. Empty maps and direct root inputs without defaults allow
the ordinary preview when no other sensitive fields are present.

### CDN rate limiters

The migrator preserves the order of SDKv2 client keys and HTTP methods when
converting their comma-separated strings to lists. For a string variable it
emits a Terraform expression that performs the SDKv2 conversion at plan time.
A singleton `response` block becomes a `response` object. Existing
name-to-ID comprehensions use the target's computed `rate_limiter_id`.

Use a known action and the matching response shape. The analyzer rejects
configured IDs, malformed literal lists, unsupported limit values and
unresolved literal dictionary or response-object names. Dictionary item
resources remain subject to their own migration rules.

Run `make test-migration-rate-limiter-config` for offline schema validation.
With Edge Rate Limiting enabled on an isolated account, set `FASTLY_API_TOKEN`
and run `make test-migration-rate-limiter-live`. The live scenario creates
and destroys a test service and compares its active version, rate limiter ID
and settings across the state move.

### Compute ACLs and their entries

The migration CLI checks that the project's `.terraform.lock.hcl` selects
the Fastly Terraform provider (`fastly/fastly`) in the range
`>= 10.3.0, < 20.0.0`. Version `10.3.0` is the minimum supported legacy
(SDKv2) release for migrating Compute ACLs and their entries. Version
`20.0.0` is the first dual-model release and the migration target.

Before rewriting the configuration, back up state in each Terraform workspace
and verify that a refreshed plan with the legacy provider shows no changes.
If saved state still contains seed values, review and apply the refresh-only
changes with `terraform apply -refresh-only`. Use a Terraform version that
supports cross-type state moves and `removed` with `destroy = false`.

Run the following commands once on the legacy configuration. The CLI works
offline and requires no Terraform binary, initialized backend, credentials,
workspace access, state file or plan export.

```bash
fastly-tf-migrate analyze .
fastly-tf-migrate migrate --dry-run .
fastly-tf-migrate migrate --write .
```

A successful preview means the HCL can be rewritten. It cannot verify that
the current Terraform workspace has matching state or that the remote ACL
is unchanged.

- **`manage_entries = true`** moves both the ACL and its entries. Declared
  prefixes and actions must match refreshed and persisted state. The target
  reconciles those prefixes and leaves future external additions unmanaged.
- **`manage_entries = false` or omitted** moves the ACL and forgets the
  entries address. SDKv2 added the configured entries when it created the
  ACL. If someone later changed an action from `BLOCK` to `ALLOW` in Fastly,
  it stays `ALLOW` after migration. **If Terraform recreates the ACL, it will
  no longer populate it with the originally configured entries.** Keep a copy
  of the original configuration if you need those entries for a future ACL.
  Only `--write` lists the affected addresses again on stderr and asks for
  confirmation. Type `forget` without quotes to confirm all listed collections.
  Declining or closing stdin blocks the entire write. Never switch the flag
  to true to work around a blocker.
- **Mixed projects** use the same write. Each ACL must have a unique owner.
  Unknown modes, conflicting addresses, multiple collections for the same
  parent and references to a collection being forgotten block the write.
  References to its parent can be rewritten.

Supported pairs are root-module singletons with the default provider and
no meta-arguments or lifecycle overrides. `compute_acl_id` must refer directly
to the parent's `.id`. The parent name and managed entries map may be literals
or direct root inputs. The ownership setting must be statically known or
omitted. A variable default can be overridden, so `manage_entries = var.owner`
blocks the write. Verify ownership separately in each workspace before making
ownership explicit. Never share a rewrite across different ownership modes.

For an unmanaged collection, `migration.tf` includes both declarations.

```hcl
moved {
  from = fastly_compute_acl.example
  to   = fastly_acl.example
}

removed {
  from = fastly_compute_acl_entries.members
  lifecycle {
    destroy = false
  }
}
```

The target provider exposes the old entries type only for state compatibility.
Its schema upgrade checks SDKv2 version 0 state even when Terraform skips the
resource read during a forget. It rejects managed state, missing or nonempty
maps and inconsistent IDs. Do not declare the legacy resource on the target.

The target provider checks moved ACLs and managed entries on their first
refresh and plan. It rejects changes to the moved values. A resource state
move cannot prove that a source address exists in every workspace or that a
different resource points to the same remote ACL. Check those identities
against the original state. Use a full plan with refresh enabled.

Review the generated files and install the matching target provider. Validate
and inspect a saved target plan in the same workspace. Require the original
ACL ID, the expected moves and forget actions, and zero remote changes. Stop
on any create, update, replacement or destroy. Apply only that reviewed plan
and verify an empty follow-up plan. No separate SDKv2 forget apply is needed.
If interrupted, inspect state and replan with the generated blocks in place.
Restoring a forgotten resource and applying it could seed the ACL again.

`make test-migration-compute-acl-entries-config` checks offline CLI operation,
then runs Terraform separately with synthetic SDKv2 state and a real target
provider against a local HTTPS endpoint. With an isolated
Fastly test account, run `make test-migration-compute-acl-unmanaged-live`
for false and omitted, and `make test-migration-compute-acl-entries-live` for
managed ownership.

### Config Store entries

Use a root-module `fastly_configstore_entries` collection with a direct
`store_id = fastly_configstore.<name>.id` reference. The supported parent
declares `name` and may explicitly set `force_destroy = false`. The CLI removes
that legacy attribute. The target provider checks that the store is empty before
deleting it. An enabled or unresolved deletion policy blocks the write.
Use the SDKv2 source range `>= 10.3.0, < 20.0.0`,
back up state and establish a clean refreshed legacy plan in each workspace.
The CLI reads configuration and the lock file offline.

- **Managed** (`manage_entries = true`). The store keeps its address and ID.
  The collection moves to `fastly_configstore_items`, `entries` becomes
  `items`, and the collection ID changes from `<store_id>/entries` to
  `<store_id>/items`. Review consumers of the old collection ID separately.
  The initial target refresh verifies the complete legacy key/value map.
  After migration Terraform reconciles declared keys and leaves external
  additions unmanaged.
- **Unmanaged** (false or omitted). The CLI retains the store and generates
  a `removed` block with `destroy = false` for the entries address. Existing
  keys retain their current values, including edits made after initial
  seeding. Terraform will no longer seed those keys if the store is recreated.
  One `forget` confirmation covers every listed unmanaged collection across
  both Compute ACLs and Config Stores. Declining leaves all files untouched.

Managed maps may be literal strings or direct root input variables. A
workspace-dependent ownership setting, multiple owners of the same parent,
or a reference to a collection being forgotten requires manual review. The
CLI withholds HCL diffs for projects containing Config Store collections.
Keep local HCL, state backups and saved Terraform plans private.

Review the saved target plan in the same workspace. Verify the original store
ID, the expected move or forget, and zero creates, updates or deletes.
The target provider rejects a managed forget, a move from unmanaged state
and a legacy parent with enabled `force_destroy`. For unmanaged entries,
persist a reviewed SDKv2 refresh-only plan so prior state records the false
ownership setting and an empty map. If interrupted, inspect the current
addresses and generate a fresh plan with the migration blocks in place.
Reapplying the original entries declaration after a forget can reseed keys.

Run `make test-migration-configstore-entries-config` for the loopback
Terraform tests or `make test-migration-configstore-entries-live` with
an isolated Fastly account for the three ownership cases.

### CDN ACL entries

Use the usual offline `analyze`, `migrate --dry-run` and `migrate --write`
commands. The supported source is SDKv2 schema version 0 with a selected
provider version `>= 10.3.0, < 20.0.0`. Back up state and verify a clean,
refreshed SDKv2 plan in each affected workspace before changing providers.

The collection and VCL service must be root-module singletons. Select the
ACL by a literal name from the same service, for example:

```hcl
service_id = fastly_service_vcl.demo.id
acl_id     = { for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }["z_blocked"]
```

For a service with one ACL, its name and the lookup key can also reference
the same declared root input. Its value can vary by workspace.

With `manage_entries = true`, the CLI renames the collection, removes the
flag and converts known decimal subnet strings to Terraform numbers. An
explicit `"0"` remains zero. Omitted or empty masks use the target default.
The provider checks service, ACL and entry identities and the complete remote
entry set on the first refresh. Review the saved target plan for state-only
moves. Future entries added outside Terraform remain unmanaged.

With `false` or the omitted default, one confirmation lists every unmanaged
collection. The generated `removed` block forgets each resource with
`destroy = false`. Existing entries stay in Fastly. A recreated ACL will
no longer be seeded. Unknown ownership, positional ACL lookups, multiple
owners, and multi-instance collections require manual review.

If interrupted, retain the generated blocks, inspect the state in the same
backend and replan with refresh enabled. If identities or contents differ,
compare the pre-move backup and current Fastly values before proceeding.

### CDN dictionary items

Run the standard offline analyze, dry-run and write commands with SDKv2
`>= 10.3.0, < 20.0.0` selected in the source lock file. Back up state and
establish a clean, refreshed SDKv2 plan in each affected workspace.
The CLI supports root singleton collections whose service ID references a
VCL service directly and whose dictionary ID selects a declared dictionary
by name from that service. For example:

```hcl
service_id    = fastly_service_vcl.demo.id
dictionary_id = { for d in fastly_service_vcl.demo.dictionary : d.name => d.dictionary_id }["a_config"]
```

- With `manage_items = true`, the CLI removes the switch and rewrites service
  references. The resource keeps the same Terraform address and
  `<service_id>/<dictionary_id>` identifier. On the first full Terraform plan,
  the provider verifies the legacy key/value map against the readable
  dictionary. Review the parent's move and a no-op for the items. Subsequent
  refreshes track only declared keys.
- With false or omitted, the shared confirmation lists the dictionary items.
  The generated `removed` block uses `destroy = false`. Review the saved
  plan for a forget at that exact address, the original IDs, and
  `legacy_manage_items = false` in the prior values. Terraform preserves
  remote keys and values. A recreated dictionary will no longer receive
  the original seed items.
- Terraform's same-type state upgrader can see the stored SDKv2 ownership
  switch, but cannot see a resource declaration or a requested forget.
  The computed-only `legacy_manage_items` field carries that evidence into
  refresh and planning. A retained declaration with unmanaged source state
  blocks. Terraform handles an explicit forget itself, so verify the prior
  ownership and the exact addresses before applying. Earlier Framework v0
  state without the SDKv2 attribute keeps its existing partial ownership.

To inspect dictionary actions in a saved plan without printing key/value pairs:

```bash
terraform show -json migration.tfplan | jq '
  .resource_changes[] | select(.type == "fastly_service_dictionary_items") |
  {address, actions: .change.actions, service_id: .change.before.service_id,
   dictionary_id: .change.before.dictionary_id,
   legacy_manage_items: .change.before.legacy_manage_items}'
```

If interrupted, inspect the addresses and IDs in the same backend and make a
fresh full plan with the generated HCL still present. Verify the remaining
state-only actions before applying. If ownership or identity differs, stop
and compare the pre-migration backup, SDKv2 configuration, and remote
dictionary. Import adopts every existing key. It is unnecessary for either
supported path.
