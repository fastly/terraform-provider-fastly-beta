## [UNRELEASED]

### BREAKING:

### ENHANCEMENTS:

### BUG FIXES:

### Dependencies:
- build(deps): `github.com/urfave/cli/v3` from 3.15.2 to 3.16.0 ([#310](https://github.com/fastly/terraform-provider-fastly-beta/pull/310))
- build(deps): `github.com/zclconf/go-cty` from 1.20.0 to 1.20.1 ([#310](https://github.com/fastly/terraform-provider-fastly-beta/pull/310))
- build(deps): `golang.org/x/crypto` from 0.61.0 to 0.62.0 ([#310](https://github.com/fastly/terraform-provider-fastly-beta/pull/310))

## 0.4.0 (December 24, 2026)

### BREAKING:

- breaking(ngwaf_signal): remove `applies_to` from `fastly_ngwaf_signal` and the `fastly_ngwaf_signals` data source, as account signals always apply to all workspaces, and drop it in the related migrator ([#296](https://github.com/fastly/terraform-provider-fastly-beta/pull/296))

### ENHANCEMENTS:

- build(release): run unit tests, including the migrator golden tests, and the `fastly-tf-migrate` build in `make release-check` ([#308](https://github.com/fastly/terraform-provider-fastly-beta/pull/308))
- test: use `fastly-example.com` for service domains in acceptance and lifecycle tests, because the test account can no longer claim `example.com` domains ([#308](https://github.com/fastly/terraform-provider-fastly-beta/pull/308))
- feat(migration): migrate the remaining logging endpoints when migrating `fastly_service_compute` to `fastly_service_compute_auto`, moving credentials into `authentication` ([#306](https://github.com/fastly/terraform-provider-fastly-beta/pull/306))
- build(migration): publish signed `fastly-tf-migrate` archives for macOS, Linux and Windows in each provider release, verified before release with a checksum, version and offline migration check, and add an installation guide ([#305](https://github.com/fastly/terraform-provider-fastly-beta/pull/305))
- test(migration): verify end-to-end migration of a project that also uses another Terraform provider, of VCL and Compute projects resumed after `migrate --write` or a discarded plan, and of projects where a blocked migration must leave configuration, lock file and state unchanged ([#304](https://github.com/fastly/terraform-provider-fastly-beta/pull/304))
- feat(migration): rename data sources that changed type (such as `fastly_compute_acls` to `fastly_acls`) together with their references, rewrite renamed result fields, and block `fastly_datacenters` lookups that index `pops` by position and arguments the target no longer accepts, leaving the project unchanged ([#299](https://github.com/fastly/terraform-provider-fastly-beta/pull/299))
- feat(migration): upgrade SDKv2 state for resources that keep their type name, including IAM provider connections from 10.6.0 ([#302](https://github.com/fastly/terraform-provider-fastly-beta/pull/302))
- feat(migration): generate product imports using each Fastly service instance’s existing ID, including services using `count` or `for_each` and services in supported local modules ([#293](https://github.com/fastly/terraform-provider-fastly-beta/pull/293))
- feat(migration): support `logging_newrelicotlp` when migrating `fastly_service_compute` to `fastly_service_compute_auto`, moving `token` into `authentication` and removing the fields that have no effect on Compute ([#294](https://github.com/fastly/terraform-provider-fastly-beta/pull/294))
- feat(backend): add IAM authentication  to `fastly_service_backend`, `fastly_service_cdn_auto` and `fastly_service_compute_auto` backends and related migrators ([#289](https://github.com/fastly/terraform-provider-fastly-beta/pull/289))
- test(migration): verify Compute ACLs attached to a Compute service through `resource_link` migrate with the service and stay linked ([#290](https://github.com/fastly/terraform-provider-fastly-beta/pull/290))
- feat(migration): migrate `enabled = false` on the `bot_management`, `ddos_protection` and `ngwaf` `product_enablement` blocks to standalone `fastly_service_product_*` resources and imports, instead of blocking the migration ([#288](https://github.com/fastly/terraform-provider-fastly-beta/pull/288))

### BUG FIXES:

- fix(migration): block `error_threshold` on Compute backends, and NGWAF workspace rule fields that the selected rule type does not support, instead of writing configuration that fails `terraform validate` ([#306](https://github.com/fastly/terraform-provider-fastly-beta/pull/306))
- fix(migration): keep `gzip_level` for FTP, SFTP, Fastly Object Storage and storage logging endpoints when moving SDKv2 service state, as HTTPS already did, so an explicit `0` or a codec no longer causes a service update after migration ([#307](https://github.com/fastly/terraform-provider-fastly-beta/pull/307))
- fix(migration): withhold the HCL diff when NGWAF alert integrations set `key` or `webhook`, or a healthcheck sets `headers`, so their values no longer appear in `fastly-tf-migrate` output ([#303](https://github.com/fastly/terraform-provider-fastly-beta/pull/303))
- fix(migration): migrate `product_enablement` blocks that set `name`, which previously blocked migration with "must be a boolean or null" ([#303](https://github.com/fastly/terraform-provider-fastly-beta/pull/303))
- fix(service_compute): reject SDKv2 state in the explicit `fastly_service_compute` resource ([#302](https://github.com/fastly/terraform-provider-fastly-beta/pull/302))
- fix(service-auto): preserve unchanged `acl_id`, `dictionary_id`, and `snippet_id` across service updates ([#295](https://github.com/fastly/terraform-provider-fastly-beta/pull/295))
- fix(product_enablement): skip the disable API call when updating `fastly_service_product_bot_management`, `fastly_service_product_ddos_protection` or `fastly_service_product_ngwaf` that the API confirms is already disabled ([#288](https://github.com/fastly/terraform-provider-fastly-beta/pull/288))
- fix(migration): verify the source provider for standalone domain moves, reject conflicting generated addresses, and identify services that require explicit activation or staging ([#292](https://github.com/fastly/terraform-provider-fastly-beta/pull/292))

### Dependencies:

- build(deps): `github.com/hashicorp/hcl/v2` from 2.25.0 to 2.26.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `github.com/urfave/cli/v3` from 3.14.0 to 3.15.2 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `golang.org/x/crypto` from 0.60.0 to 0.61.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `golang.org/x/mod` from 0.43.0 to 0.44.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `golang.org/x/net` from 0.63.0 to 0.64.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `golang.org/x/text` from 0.44.0 to 0.45.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `golang.org/x/tools` from 0.53.0 to 0.54.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))
- build(deps): `google.golang.org/grpc` from 1.85.0 to 1.86.0 ([#301](https://github.com/fastly/terraform-provider-fastly-beta/pull/301))

## 0.3.1 (December 15, 2026)

### ENHANCEMENTS:

- feat(migration): upgrade managed CDN dictionary items at their existing Terraform address and safely forget unmanaged items while preserving remote values ([#286](https://github.com/fastly/terraform-provider-fastly-beta/pull/286))
- feat(migration): move managed CDN ACL entries with their service and safely forget unmanaged collections while preserving remote entries ([#285](https://github.com/fastly/terraform-provider-fastly-beta/pull/285))
- feat(migration): move the top-level `default_host`, `default_ttl`, `http3`, `stale_if_error` and `stale_if_error_ttl` of `fastly_service_vcl` into the `settings` block of `fastly_service_cdn_auto`, and rewrite references to them as `settings[0].<attribute>` ([#284](https://github.com/fastly/terraform-provider-fastly-beta/pull/284))
- feat(migration): migrate managed Config Store entries to items and safely forget unmanaged entries while preserving existing stores and values ([#282](https://github.com/fastly/terraform-provider-fastly-beta/pull/282))
- feat(migration): prompt before forgetting the Compute ACL entries resource when `manage_entries` is `false` or omitted, preserving all prefixes and actions in Fastly ([#277](https://github.com/fastly/terraform-provider-fastly-beta/pull/277))
- test(migration): verify explicitly managed Image Optimizer default settings migrate unchanged from legacy VCL to CDN Auto, with state mover unit tests and a live `io-settings` E2E scenario ([#272](https://github.com/fastly/terraform-provider-fastly-beta/pull/272))
- feat(migration): move explicitly managed Compute ACL entries with their ACL and preserve declared prefix ownership ([#274](https://github.com/fastly/terraform-provider-fastly-beta/pull/274))
- feat(ai_runtime_control): add support for the AI Runtime Control feature resources and data sources ([#281](https://github.com/fastly/terraform-provider-fastly-beta/pull/281))
- feat(backend): add `ssl_enable_pq_kex` (`true`, `false`, or `default`) to `fastly_service_backend` and `fastly_service_cdn_auto` backends to offer post-quantum key exchange on TLS 1.3 origin connections, and migrate it from `fastly_service_vcl` ([#278](https://github.com/fastly/terraform-provider-fastly-beta/pull/278))

### BUG FIXES:

- fix(migration): preserve nested ACL and dictionary IDs, `force_destroy` and dictionary `write_only` when moving VCL services to CDN Auto

### Dependencies:

- build(deps): upgrade Go from 1.26.11 to 1.26.12
- build(deps): `github.com/fastly/go-fastly/v19` from 19.4.1 to 19.5.0 ([#280](https://github.com/fastly/terraform-provider-fastly-beta/pull/280))
- build(deps): `golang.org/x/crypto` from 0.59.0 to 0.60.0 ([#280](https://github.com/fastly/terraform-provider-fastly-beta/pull/280))
- build(deps): `golang.org/x/sys` from 0.50.0 to 0.51.0 ([#280](https://github.com/fastly/terraform-provider-fastly-beta/pull/280))
- build(deps): upgrade Go from 1.26.11 to 1.26.12

## 0.3.0 (December 08, 2026)

### BREAKING:

- breaking(backend): `ssl_client_cert` is now a top-level, non-sensitive `backend` attribute (`fastly_service_backend`, `fastly_service_cdn_auto`, `fastly_service_compute_auto`); `ssl_client_secrets` now holds only `ssl_client_key` ([#259](https://github.com/fastly/terraform-provider-fastly-beta/pull/259))
- breaking(ngwaf): `fastly_ngwaf_workspace_alert_mailing_list_integration` `authentication.address` is now a top-level, non-sensitive `address` and the `authentication` block is removed ([#259](https://github.com/fastly/terraform-provider-fastly-beta/pull/259))

### ENHANCEMENTS:

- feat(migration): preserve name-keyed dynamic snippet content references during VCL service migration and flag conflicting content ownership before writing configuration ([#261](https://github.com/fastly/terraform-provider-fastly-beta/pull/261))
- feat(migration): migrate CDN rate limiter client keys, HTTP methods and custom responses while preserving rate limiter ID references ([#262](https://github.com/fastly/terraform-provider-fastly-beta/pull/262))
- feat(sensitive): mark HTTPS logging `header_value`, Sumo Logic `url` and healthcheck `headers` sensitive, and stop marking `authentication.email` (BigQuery, GCS, Google Pub/Sub) and `authentication.access_key` (DigitalOcean, Kinesis, S3) sensitive, aligning with the sensitive fields coverage ([#259](https://github.com/fastly/terraform-provider-fastly-beta/pull/259))
- feat(migration): migrate the remaining 14 CDN logging endpoints, including Fastly Object Storage with SDKv2 10.3.0, and preserve the legacy Sumo Logic message type on CDN and Compute ([#258](https://github.com/fastly/terraform-provider-fastly-beta/pull/258))
- feat(migration): move legacy `fastly_compute_acl` state to `fastly_acl` through Terraform `moved` blocks ([#257](https://github.com/fastly/terraform-provider-fastly-beta/pull/257))
- feat(migration): add guarded storage/cloud logging authentication migrations for S3, GCS, BigQuery, Blob Storage, Cloud Files, DigitalOcean, OpenStack, Google Pub/Sub and Kinesis in CDN and Compute services, preserving expression-based credentials and rejecting ambiguous configurations ([#252](https://github.com/fastly/terraform-provider-fastly-beta/pull/252))
- feat(migration): migrate legacy VCL condition, healthcheck, header, gzip, cache, request, response object and director blocks to `fastly_service_cdn_auto` ([#253](https://github.com/fastly/terraform-provider-fastly-beta/pull/253))

### BUG FIXES:

- fix(import): set `force_destroy` and `reuse` to `false` when importing `fastly_service_cdn`, `fastly_service_compute`, `fastly_service_cdn_auto` and `fastly_service_compute_auto`, so the first plan after import no longer shows an update when the configuration leaves them unset ([#265](https://github.com/fastly/terraform-provider-fastly-beta/pull/265))
- fix(compute): applying an import of `fastly_service_compute_auto` no longer re-uploads an unchanged package and creates a new service version. An imported package is verified against the configured one by `source_code_hash`, or by hashing the configured archive when it is not set, and an unchanged package is no longer re-uploaded when other blocks change ([#265](https://github.com/fastly/terraform-provider-fastly-beta/pull/265))
- fix(logging_sftp): accept a configured password or SSH private key whose value is unknown during Terraform validation ([#258](https://github.com/fastly/terraform-provider-fastly-beta/pull/258))
- fix(migration): preserve legacy `classic` message type defaults for S3 and Cloud Files logging and normalize absent backend TLS client credentials to avoid unintended service plan changes during CDN/Compute state moves ([#252](https://github.com/fastly/terraform-provider-fastly-beta/pull/252))
- fix(logging): accept unknown configured credentials during GCS, BigQuery, Blob Storage and Google Pub/Sub validation without requiring environment fallbacks; still reject missing or explicitly empty credentials ([#252](https://github.com/fastly/terraform-provider-fastly-beta/pull/252))
- fix(collections): `fastly_service_cdn_acl_entries`, `fastly_acl_entries`, `fastly_configstore_items` and `fastly_service_dictionary_items` adopt existing remote members only on import ([#268](https://github.com/fastly/terraform-provider-fastly-beta/pull/268))

### Dependencies:

- build(deps): `github.com/hashicorp/terraform-plugin-sdk/v2` from 2.40.1 to 2.41.1 ([#260](https://github.com/fastly/terraform-provider-fastly-beta/pull/260))
- build(deps): `github.com/fastly/go-fastly/v19` from 19.3.1 to 19.4.1 ([#270](https://github.com/fastly/terraform-provider-fastly-beta/pull/270))
- build(deps): `github.com/hashicorp/hc-install` from 0.10.0 to 0.10.1 ([#270](https://github.com/fastly/terraform-provider-fastly-beta/pull/270))
- build(deps): `github.com/peterhellberg/link` from 1.2.0 to 1.3.0 ([#270](https://github.com/fastly/terraform-provider-fastly-beta/pull/270))

## 0.2.11 (November 24, 2026)

### ENHANCEMENTS:

- feat(migration): transform TLS and authentication configuration for HTTPS, Elasticsearch, Kafka, Splunk and Syslog logging endpoints, preserving legacy VCL format defaults and HTTPS gzip-level state hints ([#250](https://github.com/fastly/terraform-provider-fastly-beta/pull/250))
- feat(bot-management): add support for bot management resources, data sources and lists ([#241](https://github.com/fastly/terraform-provider-fastly-beta/pull/241))
- feat(migration): migrate legacy NGWAF resources to their renamed and split resource types in `fastly-tf-migrate` ([#249](https://github.com/fastly/terraform-provider-fastly-beta/pull/249))
- feat(migration): move state from legacy NGWAF resources to their renamed and split resource types through Terraform `moved` blocks ([#248](https://github.com/fastly/terraform-provider-fastly-beta/pull/248))
- feat(migration): add reusable expression-preserving nested object transformations for legacy CDN and Compute backend TLS credentials, withholding HCL diffs for recognized sensitive configurations and rejecting conflicting shapes before writing ([#246](https://github.com/fastly/terraform-provider-fastly-beta/pull/246))
- feat(migration): transform legacy `fastly_service_compute` HCL to `fastly_service_compute_auto` in `fastly-tf-migrate`, with live end-to-end coverage via `make test-migration-compute` ([#242](https://github.com/fastly/terraform-provider-fastly-beta/pull/242))
- feat(migration): add syntax-aware Terraform reference rewriting for legacy VCL and Compute service migrations, preserving module addresses, resource labels, `count`, `for_each`, provider aliases, and supported meta-arguments while blocking unsupported transformations before writing configuration changes ([#245](https://github.com/fastly/terraform-provider-fastly-beta/pull/245))
- feat(migration): migrate standalone `fastly_domain` resources in `fastly-tf-migrate` ([#247](https://github.com/fastly/terraform-provider-fastly-beta/pull/247))

### BUG FIXES:

- fix(bot-management): sort `fastly_bot_management_bots` and `fastly_bot_management_categories` data source results so their lists are stable across refreshes ([#251](https://github.com/fastly/terraform-provider-fastly-beta/pull/251))
- fix(logging_splunk): allow unknown configured `authentication.token` during validation without requiring `FASTLY_SPLUNK_TOKEN` ([#250](https://github.com/fastly/terraform-provider-fastly-beta/pull/250))
- fix(migration): extend legacy VCL and Compute state decoders for SDKv2 10.3.0 schema additions and reject configured backend IAM until target parity is available ([#244](https://github.com/fastly/terraform-provider-fastly-beta/pull/244))
- fix(validation): config validation now handles `dynamic` blocks whose `for_each` isn't known yet, such as one driven by an input variable during `terraform validate` ([#243](https://github.com/fastly/terraform-provider-fastly-beta/pull/243))

## 0.2.10 (November 18, 2026)

### ENHANCEMENTS:

- feat(logging): add `fastly_service_logging_fos` and the `logging_fos` nested block on `fastly_service_cdn_auto` and `fastly_service_compute_auto` for logging to Fastly Object Storage ([#239](https://github.com/fastly/terraform-provider-fastly-beta/pull/239))
- test(migration): add live end-to-end coverage for product-free `fastly_service_vcl` to `fastly_service_cdn_auto` migration, verifying state preservation and no-op plans ([#236](https://github.com/fastly/terraform-provider-fastly-beta/pull/236))
- feat(alert): add `dimensions.services` to `fastly_alert` to monitor a set of services individually for `stats` alerts ([#232](https://github.com/fastly/terraform-provider-fastly-beta/pull/232))
- feat(migration): generate standalone CDN simple-product resources and service-ID imports from legacy product enablement ([#230](https://github.com/fastly/terraform-provider-fastly-beta/pull/230))
- feat(product-enablement): add `fastly_product_ai_accelerator`, `fastly_product_ai_runtime_control`, `fastly_product_domain_research` and `fastly_product_object_storage` resources for enabling account-level products ([#227](https://github.com/fastly/terraform-provider-fastly-beta/pull/227))
- feat(migration): split legacy Bot Management, DDoS Protection and Next-Gen WAF product enablement into standalone resources with service-ID imports during VCL-to-CDN Auto migration ([#231](https://github.com/fastly/terraform-provider-fastly-beta/pull/231))
- test(migration): expand live E2E coverage to all supported CDN product migrations and fix Image Optimizer state drift during VCL-to-CDN Auto migration ([#237](https://github.com/fastly/terraform-provider-fastly-beta/pull/237))
- feat(service-compute-auto): add `moved` block state migration from legacy `fastly_service_compute` to `fastly_service_compute_auto` ([#235](https://github.com/fastly/terraform-provider-fastly-beta/pull/235))

### BUG FIXES:

- fix(service-compute-auto): default `backend.prefer_ipv6` to `true` to match legacy Compute behavior ([#235](https://github.com/fastly/terraform-provider-fastly-beta/pull/235))

### Dependencies:

- build(deps): upgrade Go from 1.26.10 to 1.26.11 ([#233](https://github.com/fastly/terraform-provider-fastly-beta/pull/233))
- build(deps): `github.com/fastly/go-fastly` from v19.1.0 to v19.2.0 ([#226](https://github.com/fastly/terraform-provider-fastly-beta/pull/226))
- build(deps): `github.com/fastly/go-fastly/v19` from 19.2.0 to 19.3.0 ([#234](https://github.com/fastly/terraform-provider-fastly-beta/pull/234))
- build(deps): `github.com/zclconf/go-cty` from 1.19.0 to 1.20.0 ([#234](https://github.com/fastly/terraform-provider-fastly-beta/pull/234))
- build(deps): `golang.org/x/mod` from 0.42.0 to 0.43.0 ([#234](https://github.com/fastly/terraform-provider-fastly-beta/pull/234))
- build(deps): `golang.org/x/sys` from 0.49.0 to 0.50.0 ([#234](https://github.com/fastly/terraform-provider-fastly-beta/pull/234))
- build(deps): `golang.org/x/text` from 0.43.0 to 0.44.0 ([#234](https://github.com/fastly/terraform-provider-fastly-beta/pull/234))
- build(deps): `github.com/fastly/go-fastly` from v19.1.0 to v19.2.0 ([#226](https://github.com/fastly/terraform-provider-fastly-beta/pull/226))

## 0.2.9 (November 10, 2026)

### ENHANCEMENTS:

- feat(migration): rewrite legacy `fastly/fastly` requirements to GA `>= 20.0.0` and migrate supported provider configuration arguments during safe dry-run/write ([#225](https://github.com/fastly/terraform-provider-fastly-beta/pull/225))
- feat(migration): require legacy `fastly/fastly` 9.1.0 to below 20.0.0, read from `.terraform.lock.hcl`, before `fastly-tf-migrate` analyzes or migrates `fastly_service_vcl` ([#221](https://github.com/fastly/terraform-provider-fastly-beta/pull/221))
- feat(migration): add explicitly authorized `fastly-tf-migrate migrate --write` with private recoverable HCL backups and stable CI change detection ([#218](https://github.com/fastly/terraform-provider-fastly-beta/pull/218))
- feat(migration): add conservative, read-only `fastly-tf-migrate migrate --dry-run` with registry-checked HCL previews ([#215](https://github.com/fastly/terraform-provider-fastly-beta/pull/215))

## 0.2.8 (November 05, 2026)

### ENHANCEMENTS:

- feat(migration): add read-only `fastly-tf-migrate analyze` preflight reporting for legacy-to-`_auto` migration ([#203](https://github.com/fastly/terraform-provider-fastly-beta/pull/203))
- feat(migration): add deterministic, source-preserving HCL rewrite planning primitives and Terraform-native migration block generation ([#210](https://github.com/fastly/terraform-provider-fastly-beta/pull/210))
- feat(ngwaf): add `terraform query` support (list resources and resource identities) for all NGWAF resources, including workspaces, account and workspace lists, alert integrations, rules, signals, redactions, thresholds, and virtual patches ([#212](https://github.com/fastly/terraform-provider-fastly-beta/pull/212))

### BUG FIXES:

- fix(api_security_operation): an empty `tag_ids` set now clears all tags from an operation on update ([#211](https://github.com/fastly/terraform-provider-fastly-beta/pull/211))

### Dependencies:

- chore(deps): upgrade `go-fastly` to v19 ([#211](https://github.com/fastly/terraform-provider-fastly-beta/pull/211))

## 0.2.7 (November 03, 2026)

### ENHANCEMENTS:

- feat(migration): add the initial `fastly-tf-migrate` CLI foundation with `urfave/cli/v3`, version reporting, and dedicated build/test targets ([#198](https://github.com/fastly/terraform-provider-fastly-beta/pull/198))
- feat(service_cdn_auto): support legacy simple product enablement state during VCL-to-CDN Auto migration ([#191](https://github.com/fastly/terraform-provider-fastly-beta/pull/191))
- feat(audit-log-event-mapping): add `fastly_audit_log_event_mapping` resource and data source for routing audit log events to integrations ([#196](https://github.com/fastly/terraform-provider-fastly-beta/pull/196))
- feat(routing-config): add `fastly_routing_config_auto` and `fastly_routing_config_domain_link` resources for domain management routing configs, using automatic versioning ([#176](https://github.com/fastly/terraform-provider-fastly-beta/pull/176))
- feat(migration): add a typed legacy-to-_auto compatibility registry for Terraform migration analysis ([#197](https://github.com/fastly/terraform-provider-fastly-beta/pull/197))

## 0.2.6 (October 27, 2026)

### ENHANCEMENTS:

- feat(ngwafworkspace): add support for automated virtual patching ([#190](https://github.com/fastly/terraform-provider-fastly-beta/pull/190))
- feat(service_cdn_auto): add a proof-of-concept state migration path from legacy `fastly_service_vcl` resources ([#180](https://github.com/fastly/terraform-provider-fastly-beta/pull/180))

## 0.2.5 (October 22, 2026)

### ENHANCEMENTS:

- feat(provider): add `api_endpoint` provider argument (and `FASTLY_API_URL` environment variable) to target a non-default Fastly API endpoint; https only ([#187](https://github.com/fastly/terraform-provider-fastly-beta/pull/187))

### BUG FIXES:

- fix(alert): `description` is now limited to 4075 characters so the appended "Managed by Terraform" text stays within the API's 4096 limit and leading/trailing whitespace no longer 
  causes an "inconsistent result after apply" error ([#186](https://github.com/fastly/terraform-provider-fastly-beta/pull/186))
- fix(docs): `fastly_service_compute_auto` package examples now set `source_code_hash` from the `fastly_package_hash` data source instead of `filesha512()`, which never matches the API hash and caused an "inconsistent result after apply" error ([#185](https://github.com/fastly/terraform-provider-fastly-beta/pull/185))

### Dependencies:

- build(deps): `github.com/fastly/go-fastly` from v17.8.0 to v18.0.0 ([#184](https://github.com/fastly/terraform-provider-fastly-beta/pull/184))

## 0.2.4 (October 20, 2026)

### ENHANCEMENTS:

- feat(docs): extend the beta testing guide with an explicit resource family workflow using `terraform query` and service-scoped discovery ([#161](https://github.com/fastly/terraform-provider-fastly-beta/pull/161))

### BUG FIXES:

- fix(ngwaf_workspace): `client_ip_headers` no longer causes an "inconsistent result after apply" error when set to an empty list ([#178](https://github.com/fastly/terraform-provider-fastly-beta/pull/178))
- fix(healthcheck): explicitly empty `headers` no longer causes an "inconsistent result after apply" error or a perpetual diff on `fastly_service_cdn_auto` and `fastly_service_compute_auto` ([#179](https://github.com/fastly/terraform-provider-fastly-beta/pull/179))

## 0.2.3 (October 13, 2026)

### ENHANCEMENTS:

- feat(query): add optional `service_id` filtering to service-scoped `terraform query` List Resources ([#172](https://github.com/fastly/terraform-provider-fastly-beta/pull/172))
- feat(image_optimizer_default_explicit): add support for explicit image optimizer defaults and `terraform query` support ([#162](https://github.com/fastly/terraform-provider-fastly-beta/pull/162))
- feat(request_setting): add `fastly_service_request_setting` explicit/default resource and `terraform query` support ([#167](https://github.com/fastly/terraform-provider-fastly-beta/pull/167))
- feat(response_object): add `fastly_service_response_object` explicit/default resource and `terraform query` support ([#170](https://github.com/fastly/terraform-provider-fastly-beta/pull/170))
- feat(fastly_service_resource_link): add support for the explicit `fastly_service_resource_link` resources and `terraform query` support ([#168](https://github.com/fastly/terraform-provider-fastly-beta/pull/168))

### BUG FIXES:

- fix(request_setting,cache_setting,rate_limiter): enum attributes (`action`, `xff`, `logger_type`) now only accept lowercase values([#171](https://github.com/fastly/terraform-provider-fastly-beta/pull/171))

## 0.2.2 (October 6, 2026)

### ENHANCEMENTS:

- feat(healthchecks_explicit): add support for explicit healthchecks and `terraform query` support ([#160](https://github.com/fastly/terraform-provider-fastly-beta/pull/160))
- feat(director): add `fastly_service_director` explicit/default resource ([#159](https://github.com/fastly/terraform-provider-fastly-beta/pull/159))
- feat(header): add `fastly_service_header` explicit/default resource for caller-managed service version lifecycle ([#163](https://github.com/fastly/terraform-provider-fastly-beta/pull/163))

### BUG FIXES:

- fix(query): restore stable resource identities for explicit resources to support `terraform query` and generated imports, excluding mutable service `version` from identity ([#155](https://github.com/fastly/terraform-provider-fastly-beta/pull/155))

### Dependencies:

- build(deps): `github.com/ProtonMail/go-crypto` from 1.5.0 to 1.5.2 ([#164](https://github.com/fastly/terraform-provider-fastly-beta/pull/164))

## 0.2.1 (October 2, 2026)

### ENHANCEMENTS:

- feat(docs): add intro content to the provider landing page ([#151](https://github.com/fastly/terraform-provider-fastly-beta/pull/151))
- feat(logging_gcs): add support for the `public_key` attribute  ([#158](https://github.com/fastly/terraform-provider-fastly-beta/pull/158))

### Dependencies:

- build(deps): `github.com/ProtonMail/go-crypto` from 1.4.1 to 1.5.0 ([#153](https://github.com/fastly/terraform-provider-fastly-beta/pull/153))

## 0.2.0 (September 29, 2026)

### BREAKING:

- resource/fastly_service_vcl, resource/fastly_service_cdn_auto: renamed `fastly_service_vcl` to `fastly_service_custom_vcl`, and its corresponding nested `vcl` block on `fastly_service_cdn_auto` to `custom_vcl` ([#127](https://github.com/fastly/terraform-provider-fastly-beta/pull/127))

### ENHANCEMENTS:

- feat(docs): add a beta testing guide, and provider overview content explaining the resource families ([#148](https://github.com/fastly/terraform-provider-fastly-beta/pull/148))
- feat(logging_grafanacloudlogs): add support for Grafana Cloud Logs, including the explicit `fastly_service_logging_grafanacloudlogs` resource ([#92](https://github.com/fastly/terraform-provider-fastly-beta/pull/92))
- feat(ngwaf_workspace_templated_signal_rules): moved Templated Signal Rules to the dedicated `fastly_ngwaf_workspace_templated_signal_rules` data source ([#90](https://github.com/fastly/terraform-provider-fastly-beta/pull/90))
- feat(logging_digitalocean): add support for Digital Ocean Logging, including the explicit `fastly_service_logging_digitalocean` resource ([#95](https://github.com/fastly/terraform-provider-fastly-beta/pull/95))
- feat(api_security_discovered_operations): add `fastly_api_security_discovered_operations` data source ([#96](https://github.com/fastly/terraform-provider-fastly-beta/pull/96))
- feat(datacenters): add `fastly_datacenters` data source ([#98](https://github.com/fastly/terraform-provider-fastly-beta/pull/98))
- feat(staging_ips): add `fastly_staging_ips` data source ([#99](https://github.com/fastly/terraform-provider-fastly-beta/pull/99))
- feat(tls_domain): add `fastly_tls_domain` data source ([#100](https://github.com/fastly/terraform-provider-fastly-beta/pull/100))
- feat(api_security_operations): add `fastly_api_security_operations` and `fastly_api_security_operation_tags` data sources ([#101](https://github.com/fastly/terraform-provider-fastly-beta/pull/101))
- feat(package_hash): add `fastly_package_hash` data source ([#103](https://github.com/fastly/terraform-provider-fastly-beta/pull/103))
- feat(services): add `fastly_services` data source ([#102](https://github.com/fastly/terraform-provider-fastly-beta/pull/102))
- feat(ip_ranges): add `fastly_ip_ranges` data source ([#104](https://github.com/fastly/terraform-provider-fastly-beta/pull/104))
- feat(logging_elasticsearch): add support for Elasticsearch Logging, including the explicit `fastly_service_logging_elasticsearch` resource ([#105](https://github.com/fastly/terraform-provider-fastly-beta/pull/105))
- feat(logging_ftp): add support for FTP Logging, including the explicit `fastly_service_logging_ftp` resource ([#107](https://github.com/fastly/terraform-provider-fastly-beta/pull/107))
- feat(logging_googlepubsub): add support for Google Cloud Pub/Sub Logging, including the explicit `fastly_service_logging_googlepubsub` resource ([#106](https://github.com/fastly/terraform-provider-fastly-beta/pull/106))
- feat(service_product_ddos_protection): Add support for 'client_challenge' mode. ([#110](https://github.com/fastly/terraform-provider-fastly-beta/pull/110))
- feat(logging_heroku): add support for Heroku Logging, including the explicit `fastly_service_logging_heroku` resource ([#108](https://github.com/fastly/terraform-provider-fastly-beta/pull/108))
- feat(logging_kafka): add support for Kafka Logging, including the explicit `fastly_service_logging_kafka` resource ([#111](https://github.com/fastly/terraform-provider-fastly-beta/pull/111))
- feat(logging_honeycomb): add support for Honeycomb Logging, including the explicit `fastly_service_logging_honeycomb` resource ([#112](https://github.com/fastly/terraform-provider-fastly-beta/pull/112))
- feat(logging_logshuttle): add support for Log Shuttle Logging, including the explicit `fastly_service_logging_logshuttle` resource ([#117](https://github.com/fastly/terraform-provider-fastly-beta/pull/117))
- feat(logging_loggly): add support for Loggly Logging, including the explicit `fastly_service_logging_loggly` resource ([#113](https://github.com/fastly/terraform-provider-fastly-beta/pull/113))
- feat(logging_kinesis): add support for Kinesis Logging, including the explicit `fastly_service_logging_kinesis` resource ([#116](https://github.com/fastly/terraform-provider-fastly-beta/pull/116))
- feat(logging_scalyr): add support for Scalyr Logging, including the explicit `fastly_service_logging_scalyr` resource ([#119](https://github.com/fastly/terraform-provider-fastly-beta/pull/119))
- feat(logging_openstack): add support for OpenStack Logging, including the explicit `fastly_service_logging_openstack` resource ([#120](https://github.com/fastly/terraform-provider-fastly-beta/pull/120))
- feat(logging_sftp): add support for SFTP Logging, including the explicit `fastly_service_logging_sftp` resource ([#124](https://github.com/fastly/terraform-provider-fastly-beta/pull/124))
- feat(logging_papertrail): add support for Papertrail Logging, including the explicit `fastly_service_logging_papertrail` resource ([#123](https://github.com/fastly/terraform-provider-fastly-beta/pull/123))
- feat(tls_configuration): add `staging_ip` attribute to the `fastly_tls_configuration` data source ([#126](https://github.com/fastly/terraform-provider-fastly-beta/pull/126))
- feat(service_settings): add `fastly_service_settings` resource for explicit service version management of general settings; CDN services only ([#128](https://github.com/fastly/terraform-provider-fastly-beta/pull/128))
- feat(rate_limiter): add explicit family support for Rate Limiting ([#134](https://github.com/fastly/terraform-provider-fastly-beta/pull/134))
- feat(dictionary): add `fastly_service_dictionary` resource for explicit service version management of Edge Dictionaries; CDN and Compute services ([#136](https://github.com/fastly/terraform-provider-fastly-beta/pull/136))
- feat(cache_settings): add explicit family support for Cache Settings ([#138](https://github.com/fastly/terraform-provider-fastly-beta/pull/138))
- feat(gzip): add `fastly_service_gzip` resource for explicit service version management of Gzip configurations; CDN services only ([#142](https://github.com/fastly/terraform-provider-fastly-beta/pull/142))
- feat(dictionaries): add `fastly_dictionaries` data source, ported from the legacy provider ([#146](https://github.com/fastly/terraform-provider-fastly-beta/pull/146))
- feat(logging_bigquery): add support for BigQuery Logging, including the explicit `fastly_service_logging_bigquery` resource
- feat(logging_blobstorage): add support for Blob Storage Logging, including the explicit `fastly_service_logging_blobstorage` resource
- feat(logging_datadog): add support for Datadog Logging, including the explicit `fastly_service_logging_datadog` resource
- feat(logging_gcs): add support for GCS Logging, including the explicit `fastly_service_logging_gcs` resource
- feat(logging_https): add support for HTTPS Logging, including the explicit `fastly_service_logging_https` resource
- feat(logging_newrelic): add support for New Relic Logging, including the explicit `fastly_service_logging_newrelic` resource
- feat(logging_newrelicotlp): add support for New Relic OTLP Logging, including the explicit `fastly_service_logging_newrelicotlp` resource
- feat(logging_s3): add support for S3 Logging, including the explicit `fastly_service_logging_s3` resource
- feat(logging_splunk): add support for Splunk Logging, including the explicit `fastly_service_logging_splunk` resource
- feat(logging_sumologic): add support for Sumo Logic Logging, including the explicit `fastly_service_logging_sumologic` resource
- feat(logging_syslog): add support for Syslog Logging, including the explicit `fastly_service_logging_syslog` resource

### BUG FIXES:

- fix(cloudfiles_logging): ensure that the `format` attribute can't be set to null ([#93](https://github.com/fastly/terraform-provider-fastly-beta/pull/93))
- fix(docs): use versionless domains in examples, show the nested `domain` block as an alternative on the TLS pages, and note that classic domains are only available on accounts created before September 16, 2025 ([#121](https://github.com/fastly/terraform-provider-fastly-beta/pull/121))
- fix(docs): correct the README list of explicit resources, and map each one to its automatic-family equivalent ([#122](https://github.com/fastly/terraform-provider-fastly-beta/pull/122))
- fix(docs): add `fastly_service_settings` to the README table of explicit resources ([#132](https://github.com/fastly/terraform-provider-fastly-beta/pull/132))
- fix(docs): fill gaps and correct errors in the HCL syntax changes guide ([#131](https://github.com/fastly/terraform-provider-fastly-beta/pull/131))
- test(service_cdn_acl): add acceptance test coverage verifying the explicit `fastly_service_cdn_acl` resource rejects Compute services ([#135](https://github.com/fastly/terraform-provider-fastly-beta/pull/135))
- fix(compute): ensure that the Compute package hash is refreshed on `import` ([#140](https://github.com/fastly/terraform-provider-fastly-beta/pull/140))
- fix(gzip, condition, cache_settings): add `RequiresReplace` to `name` and `service_id` on the explicit `fastly_service_gzip`, `fastly_service_condition`, and `fastly_service_cache_setting` resources; changing either previously called Update against a name-keyed path that no longer matched the API's actual object, rather than the destroy/recreate their docs already described

## 0.1.3 (September 8, 2026)

### ENHANCEMENTS:

- feat(logging_cloudfiles): add support for Cloudfiles Logging, including the explicit `fastly_service_logging_cloudfiles` resource ([#85](https://github.com/fastly/terraform-provider-fastly-beta/pull/85))
- feat(rtsig_key): add `fastly_tsig_key` resource and `fastly_tsig_keys` data source ([#83](https://github.com/fastly/terraform-provider-fastly-beta/pull/83))
- feat(object_storage_access_keys): add resource for managing Fastly object storage access keys ([#84](https://github.com/fastly/terraform-provider-fastly-beta/pull/84))

### BUG FIXES:

- fix(logging): reject explicit empty string on defaulted format-like attributes (`format`, `timestamp_format`, `region`, `domain`) on Optional+Computed logging attributes, which previously bypassed the schema default and caused "Provider produced inconsistent result after apply" ([#86](https://github.com/fastly/terraform-provider-fastly-beta/pull/86))

## 0.1.2 (September 8, 2026)

### BUG FIXES:

- resource/fastly_service_cdn_auto, resource/fastly_service_dynamic_vcl_snippet: add an optional `content` attribute to dynamic VCL snippet metadata (the `dynamic_snippet` block, and the standalone resource), seeded into the snippet on creation so a service whose main VCL `include`s a dynamic snippet can be created in one apply ([#78](https://github.com/fastly/terraform-provider-fastly-beta/pull/78)).

## 0.1.1 (September 8, 2026)

### BUG FIXES:

- fix(docs): add a note to the provider index page clarifying that the `-beta` suffix applies only to the Registry distribution, not to resource or data source type names ([#76](https://github.com/fastly/terraform-provider-fastly-beta/pull/76))

## 0.1.0 (September 8, 2026)

Initial beta release. Introduces the rewrite of the Fastly Terraform provider on the Plugin Framework, including:

- Automatic (_auto) service resources: nested config blocks with provider-managed version lifecycle (auto-clone, validate, activate on every CRUD).
- Service building blocks: domain, backend, ACL + ACL entries, config store + items, secret store, dictionary items, cache settings, response object, request setting, custom dashboard, syslog logging, DNS zone.
- TLS: certificates, private keys, mutual authentication, activation, subscriptions, and Platform TLS.
- Next-Gen WAF (NGWAF): account rules, workspaces, workspace rules/thresholds/lists/signals/redactions/alert integrations, virtual patching.
