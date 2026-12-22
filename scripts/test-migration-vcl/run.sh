#!/usr/bin/env bash
#
# Real Fastly/Terraform acceptance test for the legacy VCL -> CDN Auto state move.
# Deliberately does NOT enable or import any Fastly products.
# Scope: a VCL service without any product enablement. The default "basic"
# scenario has one domain and backend; VCL_MIGRATION_SCENARIO=traffic uses the
# multi-block traffic-management test configuration; VCL_MIGRATION_SCENARIO=settings
# sets non-default top-level service settings and outputs that reference them;
# VCL_MIGRATION_SCENARIO=settings_defaults writes those settings at their default
# values and references them.
# VCL_MIGRATION_SCENARIO=iam adds a backend with IAM authentication.
#
# This is deliberately opt-in: it creates and destroys LIVE Fastly services.
set -euo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tf-migrate-vcl.XXXXXX")"
PROVIDER_DIR="$WORK_DIR/provider"
MIGRATOR="$WORK_DIR/fastly-tf-migrate"
BACKUP_ROOT="$WORK_DIR/backups"
NAME_PREFIX="tf-test-migvcl-$$-$(date +%s)"
SERVICE_NAME="$NAME_PREFIX-svc"
API_BASE="${FASTLY_API_URL:-https://api.fastly.com}"
LEGACY_PROVIDER_VERSION="${LEGACY_PROVIDER_VERSION:-10.3.0}"
KEEP_WORK_DIR="${KEEP_WORK_DIR:-}"
VCL_MIGRATION_SCENARIO="${VCL_MIGRATION_SCENARIO:-basic}"
# Adds http3 = true to the settings scenario; needs the HTTP/3 entitlement.
VCL_MIGRATION_HTTP3="${VCL_MIGRATION_HTTP3:-}"
# true re-runs the migrator after --write and replans before apply, as a
# customer resuming an interrupted migration would.
MIGRATION_RESUME="${MIGRATION_RESUME:-false}"
# true first runs the migrator against the live project with unsupported
# services added, then removes them and migrates normally.
MIGRATION_BLOCKED="${MIGRATION_BLOCKED:-false}"
TRAFFIC_FIXTURE="$REPO_ROOT/internal/migration/migrate/testdata/traffic/multi_block/legacy.tf"
# Shared unit-test fixtures use example.com service domains, which the test
# account cannot claim; rewrite them to fastly-example.com on copy.
TEST_DOMAIN_SED='s/^\( *name *= *\"[^\"]*\)\.example\.com\"$/\1.fastly-example.com\"/'

PHASE="setup"
PROJECT_DIR="$WORK_DIR/project"
SERVICE_ID=""
LEGACY_LIFECYCLE_JSON=""

info() { printf '[INFO] %s\n' "$*"; }
fail() { printf '[ERROR] %s\n' "$*" >&2; exit 1; }

use_legacy_provider() {
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    export TF_CLI_CONFIG_FILE="$WORK_DIR/legacy.tfrc"
    export FASTLY_API_KEY="$FASTLY_API_TOKEN"
}

use_new_provider() {
    unset FASTLY_API_KEY
    export TF_CLI_CONFIG_FILE="$WORK_DIR/.terraformrc"
}

cleanup() {
    local status=$?
    trap - EXIT INT TERM
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH

    if (( status != 0 )); then
        printf '[ERROR] Failed in phase %s (exit %s)\n' \
            "$PHASE" "$status" >&2
        if [[ -f "$PROJECT_DIR/terraform.tfstate" ]]; then
            if grep -Fq 'resource "fastly_service_cdn_auto"' "$PROJECT_DIR/main.tf"; then
                use_new_provider
            else
                use_legacy_provider
            fi
            (cd "$PROJECT_DIR" && terraform destroy -auto-approve -input=false) ||
                info "Terraform destroy failed; attempting API cleanup"
        fi
        # Only sweep after test-project setup began, and only our unique prefix.
        if [[ -d "$PROJECT_DIR" ]]; then
            (cd "$REPO_ROOT" && go run ./scripts/cleanup-test-services -prefix "$NAME_PREFIX") ||
                info "API cleanup failed; check for services starting with $NAME_PREFIX"
        fi
    fi

    if [[ -n "$KEEP_WORK_DIR" || $status -ne 0 ]]; then
        info "Work directory retained: $WORK_DIR (contains Terraform state; keep private)"
    else
        rm -rf -- "$WORK_DIR"
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

check_prerequisites() {
    PHASE="prerequisites"
    [[ -n "${FASTLY_API_TOKEN:-}" ]] || fail "Set FASTLY_API_TOKEN for an isolated Fastly test account"
    [[ "$API_BASE" == https://* ]] || fail "FASTLY_API_URL must be an HTTPS URL"
    [[ "$LEGACY_PROVIDER_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] ||
        fail "LEGACY_PROVIDER_VERSION must be an exact published release (for example 10.3.0)"
    case "$VCL_MIGRATION_SCENARIO" in
        basic|traffic|snippets|rate_limiter|cdn_containers|settings|settings_defaults|iam) ;;
        *) fail "VCL_MIGRATION_SCENARIO must be basic, traffic, snippets, rate_limiter, cdn_containers, settings, settings_defaults or iam" ;;
    esac
    [[ "$MIGRATION_RESUME" == true || "$MIGRATION_RESUME" == false ]] ||
        fail "MIGRATION_RESUME must be true or false"
    [[ "$MIGRATION_BLOCKED" == true || "$MIGRATION_BLOCKED" == false ]] ||
        fail "MIGRATION_BLOCKED must be true or false"
    local cmd
    for cmd in terraform go jq curl cksum; do
        command -v "$cmd" >/dev/null 2>&1 || fail "Missing prerequisite: $cmd"
    done
    info "Running against $API_BASE; this test creates and deletes real Fastly resources"
}

build_binaries() {
    PHASE="build"
    mkdir -p "$PROVIDER_DIR"
    (
        cd "$REPO_ROOT"
        # Match #231's pre-GA local-provider setup. The repository's beta
        # binary will become fastly/fastly when the dual-model provider goes GA.
        go build -o "$PROVIDER_DIR/terraform-provider-fastly" .
        go build -o "$MIGRATOR" ./cmd/fastly-tf-migrate
    )
    cat > "$WORK_DIR/legacy.tfrc" <<'EOF'
provider_installation {
  direct {}
}
EOF
    cat > "$WORK_DIR/.terraformrc" <<EOF
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$PROVIDER_DIR"
  }
  direct {}
}
EOF
}

write_legacy_config() {
    PHASE="legacy-config"
    cat > "$PROJECT_DIR/main.tf" <<EOF
terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = "= $LEGACY_PROVIDER_VERSION"
    }
  }
}

provider "fastly" {}

EOF
    if [[ "$VCL_MIGRATION_SCENARIO" == cdn_containers ]]; then
        sed "$TEST_DOMAIN_SED" "$REPO_ROOT/internal/migration/migrate/testdata/traffic/cdn_containers/legacy.tf" >> "$PROJECT_DIR/main.tf"
        export TF_VAR_service_name="$SERVICE_NAME"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == snippets ]]; then
        local fixture="$REPO_ROOT/internal/migration/migrate/testdata/snippets"
        sed "$TEST_DOMAIN_SED" "$fixture/legacy/main.tf" >> "$PROJECT_DIR/main.tf"
        cp "$fixture/legacy/content.tf" "$PROJECT_DIR/"
        cp -R "$fixture/vcl" "$PROJECT_DIR/"
        export TF_VAR_service_name="$SERVICE_NAME"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == rate_limiter ]]; then
        sed -e "s/rate-limit-migration/$SERVICE_NAME/g" -e "$TEST_DOMAIN_SED" \
            "$REPO_ROOT/internal/migration/migrate/testdata/rate_limiter/response/legacy.tf" >> "$PROJECT_DIR/main.tf"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == iam ]]; then
        # Version validation accepts only Fastly ID forms for the external ID.
        local customer_id
        customer_id="$(curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" \
            "$API_BASE/current_user" | jq -er '.customer_id | strings | select(length > 0)')" ||
            fail "Could not read the customer ID for the IAM external ID"
        cat >> "$PROJECT_DIR/main.tf" <<EOF
resource "fastly_service_vcl" "demo" {
  name          = "$SERVICE_NAME"
  force_destroy = true

  domain {
    name = "$SERVICE_NAME.fastly-example.com"
  }

  backend {
    name              = "bucket"
    address           = "example.s3.us-east-1.amazonaws.com"
    port              = 443
    use_ssl           = true
    ssl_cert_hostname = "example.s3.us-east-1.amazonaws.com"
    ssl_sni_hostname  = "example.s3.us-east-1.amazonaws.com"
    iam_vendor        = "aws"
    iam_product       = "s3"
    iam_region        = "us-east-1"
    iam_role          = "arn:aws:iam::123456789012:role/tf-test-migration"
    iam_external_id   = "$customer_id"
  }
}
EOF
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == traffic ]]; then
        sed -e 's/^resource "fastly_service_vcl" "traffic"/resource "fastly_service_vcl" "demo"/' \
            -e "s/\"traffic-migration\"/\"$SERVICE_NAME\"/" \
            -e "s/\"traffic\\.example\\.com\"/\"$SERVICE_NAME.fastly-example.com\"/" \
            "$TRAFFIC_FIXTURE" >> "$PROJECT_DIR/main.tf"
        grep -Fq 'resource "fastly_service_vcl" "demo"' "$PROJECT_DIR/main.tf" ||
            fail "Traffic fixture could not be rendered"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == settings_defaults ]]; then
        cat >> "$PROJECT_DIR/main.tf" <<EOF
resource "fastly_service_vcl" "demo" {
  name               = "$SERVICE_NAME"
  force_destroy      = true
  default_ttl        = 3600
  http3              = false
  stale_if_error     = false
  stale_if_error_ttl = 43200

  domain {
    name    = "$SERVICE_NAME.fastly-example.com"
    comment = "VCL migration E2E test"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }
}

output "default_ttl" {
  value = fastly_service_vcl.demo.default_ttl
}

output "http3" {
  value = fastly_service_vcl.demo.http3
}

output "stale_if_error" {
  value = fastly_service_vcl.demo.stale_if_error
}

output "stale_if_error_ttl" {
  value = fastly_service_vcl.demo.stale_if_error_ttl
}
EOF
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == settings ]]; then
        # http3 is opt-in: it needs an entitlement the test account may lack.
        local http3_attr="" http3_output=""
        if [[ -n "$VCL_MIGRATION_HTTP3" ]]; then
            http3_attr="http3              = true"
            http3_output='output "http3" {
  value = fastly_service_vcl.demo.http3
}
'
        fi
        cat >> "$PROJECT_DIR/main.tf" <<EOF
resource "fastly_service_vcl" "demo" {
  name               = "$SERVICE_NAME"
  force_destroy      = true
  default_host       = "origin.example.com"
  default_ttl        = 7200
  stale_if_error     = true
  stale_if_error_ttl = 86400
  $http3_attr

  domain {
    name    = "$SERVICE_NAME.fastly-example.com"
    comment = "VCL migration E2E test"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }
}

output "default_host" {
  value = fastly_service_vcl.demo.default_host
}

output "default_ttl" {
  value = fastly_service_vcl.demo.default_ttl
}

output "stale_if_error" {
  value = fastly_service_vcl.demo.stale_if_error
}

output "stale_if_error_ttl" {
  value = fastly_service_vcl.demo.stale_if_error_ttl
}
$http3_output
EOF
        return
    fi
    cat >> "$PROJECT_DIR/main.tf" <<EOF
resource "fastly_service_vcl" "demo" {
  name          = "$SERVICE_NAME"
  force_destroy = true

  domain {
    name    = "$SERVICE_NAME.fastly-example.com"
    comment = "VCL migration E2E test"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }
}
EOF
}

apply_legacy() {
    PHASE="legacy-apply"
    cd "$PROJECT_DIR"
    use_legacy_provider
    terraform init -input=false
    terraform version -json | jq -e --arg version "$LEGACY_PROVIDER_VERSION" '
      .provider_selections["registry.terraform.io/fastly/fastly"] == $version
    ' >/dev/null || fail "Terraform did not select pinned legacy provider $LEGACY_PROVIDER_VERSION"
    info "Selected exact SDKv2 version $LEGACY_PROVIDER_VERSION"
    # SDKv2 exposes snippet IDs only after the service exists. Seed the
    # metadata before Terraform expands the name-keyed content instances.
    if [[ "$VCL_MIGRATION_SCENARIO" == snippets ]]; then
        terraform apply -target=fastly_service_vcl.demo -auto-approve -input=false
    fi
    terraform apply -auto-approve -input=false
    # The supported SDKv2 persisted schema is 1, not merely provider >= 9.1.
    terraform apply -refresh-only -auto-approve -input=false

    SERVICE_ID="$(terraform show -json |
        jq -r '.values.root_module.resources[]?
          | select(.address == "fastly_service_vcl.demo") | .values.id')"
    [[ -n "$SERVICE_ID" && "$SERVICE_ID" != null ]] ||
        fail "Legacy service ID missing from Terraform state"

    # `reuse` cannot be set together with `force_destroy`, even when false.
    # Snapshot the actual legacy lifecycle values; only assert reuse after the
    # move if it was present (non-null) in the source state.
    LEGACY_LIFECYCLE_JSON="$(terraform show -json | jq -c --arg id "$SERVICE_ID" '
      .values.root_module.resources[]?
      | select(.address == "fastly_service_vcl.demo" and .values.id == $id)
      | {force_destroy: .values.force_destroy, reuse: .values.reuse}
    ')"
    [[ -n "$LEGACY_LIFECYCLE_JSON" ]] ||
        fail "Legacy lifecycle attributes missing from Terraform state"
    jq -e '.force_destroy == true' <<< "$LEGACY_LIFECYCLE_JSON" >/dev/null ||
        fail "Expected legacy force_destroy=true in Terraform state"

    # Check persisted schema separately from the lockfile version.
    terraform state pull > "$WORK_DIR/legacy-state-check.json"
    jq -e --arg id "$SERVICE_ID" '
      [.resources[]? | select(.type == "fastly_service_vcl" and .name == "demo")
       | .instances[]? | select(.schema_version == 1 and .attributes.id == $id)]
      | length == 1
    ' "$WORK_DIR/legacy-state-check.json" >/dev/null ||
        fail "Legacy persisted VCL state must have schema version 1 and the same service ID"
    # The state check file may include secrets; do not keep a redundant copy.
    rm -f "$WORK_DIR/legacy-state-check.json"
    info "Legacy VCL service $SERVICE_ID has persisted schema 1"
}

snapshot_live_service() {
    local destination="$1"
    local body
    body="$(curl --fail --silent --show-error \
        -H "Fastly-Key: $FASTLY_API_TOKEN" "$API_BASE/service/$SERVICE_ID")"
    printf '%s\n' "$body" | jq -e --arg id "$SERVICE_ID" \
        --arg name "$SERVICE_NAME" '.id == $id and .name == $name' >/dev/null ||
        fail "Live Fastly service identity does not match $SERVICE_ID / $SERVICE_NAME"
    # Ignore volatile API metadata; a migration must not change the identity,
    # name, or active service version.
    # GET /service/{id} reports the active version only in versions[].
    printf '%s\n' "$body" |
        jq -S '{id, name, active_version: ([.versions[]? | select(.active == true) | .number] | max)}' > "$destination"
    jq -e '.active_version | type == "number"' "$destination" >/dev/null ||
        fail "Live service has no active version"
    if [[ "$VCL_MIGRATION_SCENARIO" == cdn_containers ]]; then
        "$REPO_ROOT/scripts/test-migration-cdn-containers/snapshot.sh" "$destination" "${2:-verify}"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == snippets ]]; then
        "$REPO_ROOT/scripts/test-migration-snippets/snapshot.sh" "$destination" "$PROJECT_DIR"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == rate_limiter ]]; then
        local active limiter_id
        active="$(jq -er '.active_version' "$destination")"
        # Both SDKv2 and CDN Auto must expose the API identity through the migrated output.
        limiter_id="$(terraform output -json limiter_ids | jq -er '.burst | strings | select(length > 0)')"
        curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" \
            "$API_BASE/service/$SERVICE_ID/version/$active/rate-limiters" |
            jq -eS --arg id "$limiter_id" '
              select(length == 1 and .[0].id == $id and .[0].name == "burst")
              | .[0] | {id, name, action, client_key, http_methods, rps_limit, window_size,
                        penalty_box_duration, feature_revision, uri_dictionary_name, response,
                        response_object_name, logger_type}' > "$destination.limiter"
        jq -S --slurpfile limiter "$destination.limiter" '. + {rate_limiter: $limiter[0]}' \
            "$destination" > "$destination.tmp"
        mv -- "$destination.tmp" "$destination"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == settings_defaults ]]; then
        local active
        active="$(jq -er '.active_version' "$destination")"
        curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" \
            "$API_BASE/service/$SERVICE_ID/version/$active/settings" |
            jq -eS '{"general.default_host": ."general.default_host",
                     "general.default_ttl": ."general.default_ttl",
                     "general.stale_if_error": ."general.stale_if_error",
                     "general.stale_if_error_ttl": ."general.stale_if_error_ttl"}' \
            > "$destination.settings"
        jq -e '."general.default_ttl" == 3600 and ."general.stale_if_error_ttl" == 43200' \
            "$destination.settings" >/dev/null ||
            fail "Live service does not carry the default settings"
        jq -S --slurpfile settings "$destination.settings" '. + {settings: $settings[0]}' \
            "$destination" > "$destination.tmp"
        rm -f -- "$destination.settings"
        mv -- "$destination.tmp" "$destination"
        return
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == settings ]]; then
        local active
        active="$(jq -er '.active_version' "$destination")"
        curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" \
            "$API_BASE/service/$SERVICE_ID/version/$active/settings" |
            jq -eS '{"general.default_host": ."general.default_host",
                     "general.default_ttl": ."general.default_ttl",
                     "general.stale_if_error": ."general.stale_if_error",
                     "general.stale_if_error_ttl": ."general.stale_if_error_ttl",
                     "general.http3": (."general.http3" // null)}' \
            > "$destination.settings"
        jq -e '."general.default_ttl" == 7200 and ."general.default_host" == "origin.example.com"' \
            "$destination.settings" >/dev/null ||
            fail "Live service does not carry the configured settings"
        jq -S --slurpfile settings "$destination.settings" '. + {settings: $settings[0]}' \
            "$destination" > "$destination.tmp"
        rm -f -- "$destination.settings"
        mv -- "$destination.tmp" "$destination"
        return
    fi
    local kinds
    case "$VCL_MIGRATION_SCENARIO" in
        traffic) kinds="backend healthcheck condition director header gzip cache_settings request_settings response_object" ;;
        # Backend IAM signing settings must be unchanged.
        iam) kinds="backend" ;;
        *) return 0 ;;
    esac

    # Traffic blocks on the active version, including director backend
    # associations and API-filled gzip lists, must be unchanged.
    local version kind
    version="$(jq -r '.active_version' "$destination")"
    for kind in $kinds; do
        curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" \
            "$API_BASE/service/$SERVICE_ID/version/$version/$kind" |
            jq -S --arg kind "$kind" '{($kind): [.[]
                | del(.created_at, .updated_at, .deleted_at, .version, .service_id)
                | if has("backends") then .backends |= sort else . end] | sort_by(.name)}' \
            > "$destination.$kind.part"
    done
    jq -s -S 'add' "$destination" "$destination".*.part > "$destination.tmp"
    rm -f -- "$destination".*.part
    mv -- "$destination.tmp" "$destination"
}

project_snapshot() {
    (cd "$PROJECT_DIR" && find . -path ./.terraform -prune -o -type f -print | LC_ALL=C sort | xargs cksum)
}

backup_snapshot() {
    [[ ! -d "$BACKUP_ROOT" ]] || (cd "$BACKUP_ROOT" && find . -print | LC_ALL=C sort)
}

expect_blocked_run() {
    local code=0 rule
    "$MIGRATOR" "$@" > "$WORK_DIR/blocked.out" 2>&1 || code=$?
    [[ "$code" == 3 ]] || { cat "$WORK_DIR/blocked.out" >&2; fail "fastly-tf-migrate $1 exited $code, want 3 (blocked)"; }
    grep -Eq '(Status|Migration (dry-run|write)): BLOCKED' "$WORK_DIR/blocked.out" ||
        fail "fastly-tf-migrate $* did not report BLOCKED"
    for rule in cdn-attr-stage-true cdn-attr-activate-false; do
        grep -Fq "[$rule]" "$WORK_DIR/blocked.out" ||
            fail "fastly-tf-migrate $* did not report $rule"
    done
}

# A blocked migration must leave a live project exactly as it was: no HCL,
# lock file, state or backup changes. The unsupported services exist only in
# configuration and are never applied.
expect_blocked_live_project() {
    PHASE="migrate-blocked"
    cd "$PROJECT_DIR"
    [[ -f terraform.tfstate && -f .terraform.lock.hcl ]] ||
        fail "Blocked-migration check needs the applied legacy project"
    cat > blocked_stage.tf <<EOF
resource "fastly_service_vcl" "blocked_stage" {
  name  = "$SERVICE_NAME-blocked-stage"
  stage = true
  domain {
    name = "$SERVICE_NAME-blocked-stage.fastly-example.com"
  }
}
EOF
    cat > blocked_activate.tf <<EOF
resource "fastly_service_vcl" "blocked_activate" {
  name     = "$SERVICE_NAME-blocked-activate"
  activate = false
  domain {
    name = "$SERVICE_NAME-blocked-activate.fastly-example.com"
  }
}
EOF
    local files backups
    files="$(project_snapshot)"
    backups="$(backup_snapshot)"
    expect_blocked_run analyze .
    expect_blocked_run migrate --dry-run .
    expect_blocked_run migrate --write --backup-dir "$BACKUP_ROOT" .
    [[ "$files" == "$(project_snapshot)" ]] ||
        fail "Blocked migration changed project files, the lock file or state"
    [[ "$backups" == "$(backup_snapshot)" ]] ||
        fail "Blocked migration wrote a backup or left a migration lock"
    [[ ! -e migration.tf ]] || fail "Blocked migration created migration.tf"
    rm -f -- blocked_stage.tf blocked_activate.tf
    info "Blocked migration left HCL, lock file, state and backups unchanged"
}

run_migrator() {
    PHASE="migrate"
    cd "$PROJECT_DIR"
    "$MIGRATOR" analyze . | tee "$WORK_DIR/analyze-before.txt"
    local before
    before="$(cksum main.tf)"
    "$MIGRATOR" migrate --dry-run . | tee "$WORK_DIR/dry-run.txt"
    grep -Fxq 'Migration dry-run: READY' "$WORK_DIR/dry-run.txt" ||
        fail "Migration dry-run was not READY"
    grep -Fxq 'Resources to move: 1' "$WORK_DIR/dry-run.txt" ||
        fail "Expected one VCL service move"
    [[ "$before" == "$(cksum main.tf)" && ! -e migration.tf ]] ||
        fail "Dry-run modified Terraform configuration"

    "$MIGRATOR" migrate --write --backup-dir "$BACKUP_ROOT" .
    grep -Fq 'resource "fastly_service_cdn_auto" "demo"' main.tf ||
        fail "Main resource was not rewritten to fastly_service_cdn_auto"
    ! grep -Fq 'resource "fastly_service_vcl"' main.tf ||
        fail "Legacy VCL resource still present"
    grep -Eq 'from[[:space:]]*=[[:space:]]*fastly_service_vcl\.demo' migration.tf ||
        fail "Missing moved.from in migration.tf"
    grep -Eq 'to[[:space:]]*=[[:space:]]*fastly_service_cdn_auto\.demo' migration.tf ||
        fail "Missing moved.to in migration.tf"
    grep -Fq 'version = ">= 20.0.0"' main.tf ||
        fail "Migrated provider requirement must use GA >= 20.0.0"

    if [[ "$VCL_MIGRATION_SCENARIO" == settings_defaults ]]; then
        local attribute
        for attribute in default_ttl http3 stale_if_error stale_if_error_ttl; do
            grep -Fq "fastly_service_cdn_auto.demo.settings[0].$attribute" main.tf ||
                fail "Output reference to $attribute was not rewritten to settings[0]"
        done
        ! grep -Fq 'fastly_service_vcl.demo' main.tf ||
            fail "Reference to the legacy service remains"
    fi

    if [[ "$VCL_MIGRATION_SCENARIO" == settings ]]; then
        local attribute
        local attributes="default_host default_ttl stale_if_error stale_if_error_ttl"
        [[ -z "$VCL_MIGRATION_HTTP3" ]] || attributes="$attributes http3"
        for attribute in $attributes; do
            grep -Fq "fastly_service_cdn_auto.demo.settings[0].$attribute" main.tf ||
                fail "Output reference to $attribute was not rewritten to settings[0]"
        done
        ! grep -Fq 'fastly_service_vcl.demo' main.tf ||
            fail "Reference to the legacy service remains"
    fi

    ! grep -Fq 'product_enablement' main.tf ||
        fail "VCL fixture unexpectedly includes product enablement"
    ! grep -Fq 'fastly_service_product_' migration.tf ||
        fail "VCL-only migration generated a product resource"
    ! grep -Eq '^[[:space:]]*import[[:space:]]*\{' migration.tf ||
        fail "VCL-only migration unexpectedly generated an import block"

    # --write must produce a recoverable private HCL backup.
    [[ -n "$(find "$BACKUP_ROOT" -type f -name manifest.json -print -quit)" ]] ||
        fail "Migration recovery manifest was not created"
    info "Wrote migrated HCL with a recovery backup"
}

manifest_count() {
    find "$BACKUP_ROOT" -type f -name manifest.json | wc -l | tr -d ' '
}

# Stopped after --write, before any Terraform run: the state still holds the
# legacy address. Re-running every migrator step must change nothing.
resume_after_write() {
    PHASE="resume-after-write"
    cd "$PROJECT_DIR"
    local files manifests
    files="$(cksum main.tf migration.tf)"
    manifests="$(manifest_count)"
    "$MIGRATOR" analyze . > "$WORK_DIR/analyze-resume.txt"
    "$MIGRATOR" migrate --dry-run . > "$WORK_DIR/dry-run-resume.txt"
    grep -Fxq 'Resources to move: 0' "$WORK_DIR/dry-run-resume.txt" ||
        fail "Resumed dry-run proposes another state move"
    grep -Fxq 'Files to change: 0' "$WORK_DIR/dry-run-resume.txt" ||
        fail "Resumed dry-run proposes further HCL changes"
    "$MIGRATOR" migrate --write --backup-dir "$BACKUP_ROOT" . > "$WORK_DIR/write-resume.txt"
    grep -Fq 'Migration complete: no changes necessary.' "$WORK_DIR/write-resume.txt" ||
        fail "Resumed migrate --write was not a no-op"
    [[ "$files" == "$(cksum main.tf migration.tf)" ]] ||
        fail "Resumed migrate --write modified the migrated configuration"
    [[ "$manifests" == "$(manifest_count)" ]] ||
        fail "Resumed migrate --write created another recovery backup"
    info "Resumed after --write: analyze, dry-run and write are no-ops"
}

plan_summary() {
    jq -S '[.resource_changes[]? | {address, previous_address, actions: .change.actions,
        importing: (.change.importing != null)}] | sort_by(.address)' "$1"
}

# Parse go-fastly HTTP dumps from the Terraform provider's debug trace.
provider_calls() {
    grep -a -E -o 'http\.Request \(dump\): \\?"[A-Z]+ [^ ]+' "$1" |
        sed -E 's/^.*"([A-Z]+ )/\1/' | sort -u || true
}

assert_no_mutating_service_calls() {
    local trace="$1" calls unsafe
    calls="$(provider_calls "$trace")"
    if ! grep -q -E '^(GET|HEAD) /service/' <<< "$calls"; then
        fail "No service GET/HEAD captured; provider HTTP audit was not active"
    fi
    if [[ "$VCL_MIGRATION_SCENARIO" == cdn_containers ]]; then
        local active kind
        active="$(jq -er '.active_version' "$WORK_DIR/service-before.json")"
        for kind in acl dictionary; do
            grep -Fxq "GET /service/$SERVICE_ID/version/$active/$kind" <<< "$calls" ||
                fail "Missing $kind read in the migration trace"
        done
        if grep -qvE '^(GET|HEAD) ' <<< "$calls"; then
            fail "Unexpected Fastly write during CDN container migration"
        fi
    fi
    unsafe="$(awk '$1 !~ /^(GET|HEAD)$/ && $2 ~ /^\/(service|enabled-products|rate-limiters)\// {print}' <<< "$calls")"
    [[ -z "$unsafe" ]] ||
        fail "Provider made mutating service, product or rate limiter API requests during migration: $unsafe"
    info "Observed service refresh calls but no mutating service, product or rate limiter API requests"
}

plan_apply_and_verify() {
    PHASE="new-plan"
    cd "$PROJECT_DIR"
    use_new_provider
    # Pre-GA dev_override, consistent with the existing product test: no 20.x
    # registry package yet. The stale *test-project* lockfile can be dropped.
    rm -f .terraform.lock.hcl
    terraform validate

    local trace="$WORK_DIR/migration-provider-trace.log"
    : > "$trace"
    export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$trace"

    terraform plan -input=false -out="$WORK_DIR/migration.tfplan"
    terraform show -json "$WORK_DIR/migration.tfplan" > "$WORK_DIR/migration-plan.json"

    # State cannot show that a default was written out in the configuration, so
    # a service that references a default-valued setting gets its settings block
    # from one in-place update. Nothing may be created, replaced or destroyed.
    local allowed_update=""
    [[ "$VCL_MIGRATION_SCENARIO" != settings_defaults ]] || allowed_update="fastly_service_cdn_auto.demo"
    local unsafe
    unsafe="$(jq -r --arg allowed "$allowed_update" '
      .resource_changes[]?
      | select((.change.actions | all(. == "no-op" or . == "read")) | not)
      | select(.address != $allowed or .change.actions != ["update"])
      | "\(.address): \(.change.actions | join(","))"
    ' "$WORK_DIR/migration-plan.json")"
    [[ -z "$unsafe" ]] ||
        fail "Migration plan contains create/update/delete/replace actions: $unsafe"

    if [[ "$VCL_MIGRATION_SCENARIO" == settings_defaults ]]; then
        # Besides the default settings block, only values the plan marks as
        # unknown (new version numbers and computed fields) may differ. Any
        # other change to the service, such as a backend or domain, fails.
        jq -e '
          def prune($v; $u):
            if ($u | type) == "boolean" then (if $u then null else $v end)
            elif ($u | type) == "object" and ($v | type) == "object" then
              $v | with_entries(select(($u[.key] // false) != true)
                                | .value = prune(.value; $u[.key] // false))
            elif ($u | type) == "array" and ($v | type) == "array" then
              [range(0; $v | length) as $i | prune($v[$i]; $u[$i] // false)]
            else $v end;
          [.resource_changes[]?
           | select(.address == "fastly_service_cdn_auto.demo")
           | .change as $c
           | ($c.after_unknown // {}) as $u
           | select(
               (($c.before.settings // []) | length) == 0
               and (($c.after.settings // []) | length) == 1
               and ($c.after.settings[0]
                 | .default_ttl == 3600 and .http3 == false
                   and .stale_if_error == false and .stale_if_error_ttl == 43200
                   and ((.default_host // "") == ""))
               and (prune($c.before | del(.settings); $u) == prune($c.after | del(.settings); $u)))]
          | length == 1
        ' "$WORK_DIR/migration-plan.json" >/dev/null ||
            fail "Plan changes more than adding the default settings block and computed version fields"
    fi

    jq -e '
      [.resource_changes[]?
       | select(.address == "fastly_service_cdn_auto.demo"
          and .previous_address == "fastly_service_vcl.demo")]
      | length == 1
    ' "$WORK_DIR/migration-plan.json" >/dev/null ||
        fail "Terraform plan did not identify the legacy VCL -> CDN Auto move"

    local actual_imports
    actual_imports="$(jq '[.resource_changes[]?
      | select(.change.importing != null)] | length' "$WORK_DIR/migration-plan.json")"
    [[ "$actual_imports" == 0 ]] ||
        fail "VCL-only migration must have zero imports; got $actual_imports"
    if [[ "$VCL_MIGRATION_SCENARIO" == cdn_containers ]]; then
        jq -e --slurpfile before "$WORK_DIR/service-before.json" '
          (.resource_changes | length) == 1 and
          (.resource_changes[0].change | .actions == ["no-op"] and
              .after.id == $before[0].id and .after.active_version == $before[0].active_version and
              .after.acl == $before[0].acl and .after.dictionary == $before[0].dictionary) and
          all(.output_changes[]; .actions == ["no-op"])
        ' "$WORK_DIR/migration-plan.json" >/dev/null ||
            fail "CDN service, nested containers or ID outputs changed in the migration plan"
    fi
    info "Migration plan: VCL state move, zero imports, no infrastructure changes"

    if [[ "$MIGRATION_RESUME" == true ]]; then
        # Stopped after saving the plan: discard it and plan again.
        PHASE="resume-replan"
        plan_summary "$WORK_DIR/migration-plan.json" > "$WORK_DIR/plan-summary.json"
        rm -f -- "$WORK_DIR/migration.tfplan"
        terraform plan -input=false -out="$WORK_DIR/migration.tfplan"
        terraform show -json "$WORK_DIR/migration.tfplan" > "$WORK_DIR/migration-plan-resumed.json"
        plan_summary "$WORK_DIR/migration-plan-resumed.json" |
            diff -u "$WORK_DIR/plan-summary.json" - ||
            fail "Replanning after an interruption changed the planned moves or actions"
        info "Resumed after a discarded plan: the new plan has the same moves and actions"
    fi

    PHASE="new-apply"
    terraform apply -input=false "$WORK_DIR/migration.tfplan"

    PHASE="new-no-op"
    local code=0
    terraform plan -detailed-exitcode -input=false || code=$?
    [[ "$code" -eq 0 ]] ||
        fail "Final Terraform plan was not a no-op (exit code $code)"

    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    if [[ "$VCL_MIGRATION_SCENARIO" != settings_defaults ]]; then
        assert_no_mutating_service_calls "$trace"
    fi
    terraform state list > "$WORK_DIR/new-state-addresses.txt"
    grep -Fxq 'fastly_service_cdn_auto.demo' "$WORK_DIR/new-state-addresses.txt" ||
        fail "Target CDN Auto service missing from Terraform state"
    ! grep -Fxq 'fastly_service_vcl.demo' "$WORK_DIR/new-state-addresses.txt" ||
        fail "Legacy VCL state address still present"
    ! grep -Fq 'fastly_service_product_' "$WORK_DIR/new-state-addresses.txt" ||
        fail "VCL-only migration unexpectedly contains product state"

    terraform show -json | jq -e --arg id "$SERVICE_ID" \
      --argjson legacy "$LEGACY_LIFECYCLE_JSON" '
      [.values.root_module.resources[]?
       | select(.address == "fastly_service_cdn_auto.demo"
           and .values.id == $id
           and .values.force_destroy == $legacy.force_destroy
           and ($legacy.reuse == null or .values.reuse == $legacy.reuse))]
      | length == 1
    ' >/dev/null || fail "CDN Auto state lost service ID or legacy lifecycle settings"

    if [[ "$VCL_MIGRATION_SCENARIO" == settings ]]; then
        # The mover carried the settings, so the first plan was already a no-op
        # (checked above) and the references still evaluate to the same values.
        terraform show -json | jq -e --arg http3 "$VCL_MIGRATION_HTTP3" '
          [.values.root_module.resources[]?
           | select(.address == "fastly_service_cdn_auto.demo")
           | .values.settings[]?
           | select(.default_host == "origin.example.com" and .default_ttl == 7200
               and .stale_if_error == true and .stale_if_error_ttl == 86400
               and (($http3 == "") or .http3 == true))]
          | length == 1
        ' >/dev/null || fail "CDN Auto state lost the migrated settings"
        terraform output -json | jq -e --arg http3 "$VCL_MIGRATION_HTTP3" '
          .default_host.value == "origin.example.com" and .default_ttl.value == 7200
          and .stale_if_error.value == true and .stale_if_error_ttl.value == 86400
          and (($http3 == "") or .http3.value == true)
        ' >/dev/null || fail "Migrated outputs do not evaluate to the legacy settings"
        info "Settings were carried over and the rewritten references keep their values"
    fi

    "$MIGRATOR" analyze . > "$WORK_DIR/analyze-after.txt"
    "$MIGRATOR" migrate --dry-run . > "$WORK_DIR/dry-run-after.txt"
    grep -Fxq 'Resources to move: 0' "$WORK_DIR/dry-run-after.txt" ||
        fail "Repeated migration still proposes a state move"
    grep -Fxq 'Files to change: 0' "$WORK_DIR/dry-run-after.txt" ||
        fail "Repeated migration is not idempotent"
}

main() {
    [[ $# -eq 0 ]] || fail "Usage: $0"
    check_prerequisites
    unset TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_init TF_CLI_ARGS_plan TF_CLI_ARGS_apply TF_CLI_ARGS_destroy
    build_binaries

    mkdir -p "$PROJECT_DIR"
    info "Starting VCL -> CDN Auto state-migration acceptance test ($VCL_MIGRATION_SCENARIO scenario)"
    write_legacy_config
    apply_legacy
    snapshot_live_service "$WORK_DIR/service-before.json" seed

    [[ "$MIGRATION_BLOCKED" == false ]] || expect_blocked_live_project
    run_migrator
    [[ "$MIGRATION_RESUME" == false ]] || resume_after_write
    plan_apply_and_verify

    PHASE="verify-live"
    snapshot_live_service "$WORK_DIR/service-after.json"
    if [[ "$VCL_MIGRATION_SCENARIO" == settings_defaults ]]; then
        # The one in-place update adds the settings block and activates exactly
        # one new version; everything else, including the settings, is unchanged.
        jq -e --slurpfile before "$WORK_DIR/service-before.json" \
            '.active_version == $before[0].active_version + 1
             and (del(.active_version) == ($before[0] | del(.active_version)))' \
            "$WORK_DIR/service-after.json" >/dev/null ||
            fail "Live service changed beyond one new active version"
    else
        diff -u "$WORK_DIR/service-before.json" "$WORK_DIR/service-after.json" ||
            fail "Live Fastly service identity/name/active version or traffic configuration changed during migration"
    fi

    PHASE="destroy"
    cd "$PROJECT_DIR"
    terraform destroy -auto-approve -input=false
    info "VCL -> CDN Auto state-migration acceptance test PASSED$([[ "$MIGRATION_RESUME" == false ]] || echo " (resumed)")$([[ "$MIGRATION_BLOCKED" == false ]] || echo " (after a blocked attempt)")"
}

main "$@"
