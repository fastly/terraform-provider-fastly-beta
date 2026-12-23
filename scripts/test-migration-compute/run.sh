#!/usr/bin/env bash

# End-to-end test for the fastly_service_compute -> fastly_service_compute_auto
# migration (fastly-tf-migrate plus the provider's MoveState).
#
#   1. The migrator must refuse activate = false before writing anything
#   2. Create a legacy fastly_service_compute (package, domain, backend, and a
#      resource_link to a fastly_compute_acl) with the legacy fastly/fastly
#      provider, then refresh state (schema v0)
#   3. fastly-tf-migrate analyze -> migrate --dry-run -> migrate --write
#   4. Switch to the locally built dual-model provider
#   5. terraform plan: the service and ACL must be moved, never created or
#      deleted (so never replaced), the plan must record both previous
#      addresses, and neither the ACL nor the resource_link may change
#   6. terraform apply, then a final plan that must be a no-op (exit code 0)
#   7. The service and ACL IDs must be unchanged, and the active version must
#      still link the original ACL under the original link ID
#   8. terraform destroy
#
# MIGRATION_RESUME=true also resumes an interrupted migration twice: it
# re-runs every migrator step after --write, then discards the saved plan and
# plans again before applying.
#
# MIGRATION_BLOCKED=true first runs the migrator against the live project with
# unsupported services added, requires it to refuse without changing HCL, the
# lock file, state or backups, then removes them and migrates normally.
#
# Requires FASTLY_API_TOKEN. Creates a real service and Compute ACL; both are
# destroyed at the end, or deleted through the API if the run fails.

set -euo pipefail
umask 077

RED='\033[0;31m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m'

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tf-migrate-compute.XXXXXX")"
PROVIDER_DIR="$WORK_DIR/provider"
BACKUP_DIR="$WORK_DIR/backups"
MIGRATOR="$WORK_DIR/fastly-tf-migrate"
PACKAGE="$REPO_ROOT/internal/acceptance_tests/fixtures/packages/valid.tar.gz"

NAME_PREFIX="tf-test-migcompute-$$"
SERVICE_NAME="$NAME_PREFIX-svc"
# Compute ACL names do not allow hyphens.
ACL_NAME="tf_test_migcompute_$$"
API_BASE="${FASTLY_API_URL:-https://api.fastly.com}"
LEGACY_PROVIDER_VERSION="${LEGACY_PROVIDER_VERSION:-9.5.0}"
PROJECT_DIR="$WORK_DIR/project"
KEEP_WORK_DIR="${KEEP_WORK_DIR:-}"
MIGRATION_RESUME="${MIGRATION_RESUME:-false}"
MIGRATION_BLOCKED="${MIGRATION_BLOCKED:-false}"
PHASE="setup"
LEGACY_ID=""
LEGACY_LIFECYCLE_JSON=""
ACL_ID=""
LINK_ID=""
LEGACY_ACTIVE_VERSION=""

log_info()    { echo -e "${BLUE}[INFO]${NC} $*"; }
log_success() { echo -e "${GREEN}[SUCCESS]${NC} $*"; }
log_error()   { echo -e "${RED}[ERROR]${NC} $*"; }
log_step()    { echo -e "\n${BLUE}===${NC} $* ${BLUE}===${NC}\n"; }

api() {
    local method=$1 path=$2
    shift 2
    curl --fail --silent --show-error -X "$method" -H "Fastly-Key: $FASTLY_API_TOKEN" "$@" "$API_BASE$path"
}

use_legacy_provider() {
    unset TF_CLI_CONFIG_FILE FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    # The legacy provider reads FASTLY_API_KEY; the dual-model one reads FASTLY_API_TOKEN.
    export FASTLY_API_KEY="$FASTLY_API_TOKEN"
}

use_ga_provider() {
    unset FASTLY_API_KEY
    export TF_CLI_CONFIG_FILE="$WORK_DIR/.terraformrc"
}

cleanup() {
    local exit_code=$?
    trap - EXIT INT TERM
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    if [ $exit_code -ne 0 ]; then
        log_error "Script failed in phase '$PHASE' with exit code $exit_code"
        if [ -f "$PROJECT_DIR/terraform.tfstate" ]; then
            (cd "$PROJECT_DIR" && terraform destroy -auto-approve -input=false) \
                || log_error "terraform destroy failed; falling back to API sweep"
        fi
        (cd "$REPO_ROOT" && go run ./scripts/cleanup-test-services -prefix "$NAME_PREFIX") \
            || log_error "API sweep failed; check for leftover services named $NAME_PREFIX*"
        if [ -n "$ACL_ID" ]; then
            api DELETE "/resources/acls/$ACL_ID" > /dev/null 2>&1 \
                || log_error "ACL cleanup failed; check for a leftover Compute ACL named $ACL_NAME"
        fi
    fi
    if [ -n "$KEEP_WORK_DIR" ] || [ $exit_code -ne 0 ]; then
        log_info "Work directory kept at: $WORK_DIR"
    else
        rm -rf "$WORK_DIR"
    fi
    exit $exit_code
}
trap cleanup EXIT INT TERM

check_prerequisites() {
    PHASE="prerequisites"
    if [ -z "${FASTLY_API_TOKEN:-}" ]; then
        log_error "FASTLY_API_TOKEN is not set"
        exit 1
    fi
    if [ "$MIGRATION_RESUME" != true ] && [ "$MIGRATION_RESUME" != false ]; then
        log_error "MIGRATION_RESUME must be true or false"
        exit 1
    fi
    if [ "$MIGRATION_BLOCKED" != true ] && [ "$MIGRATION_BLOCKED" != false ]; then
        log_error "MIGRATION_BLOCKED must be true or false"
        exit 1
    fi
    local cmd
    for cmd in terraform go jq curl; do
        if ! command -v "$cmd" > /dev/null 2>&1; then
            log_error "Required command '$cmd' not found"
            exit 1
        fi
    done
    if [ ! -f "$PACKAGE" ]; then
        log_error "Compute package fixture not found: $PACKAGE"
        exit 1
    fi
}

build_binaries() {
    PHASE="build"
    log_step "Building provider and migrator"
    mkdir -p "$PROVIDER_DIR" "$PROJECT_DIR"
    cd "$REPO_ROOT"
    # The migrator keeps source = "fastly/fastly", so the local build is served
    # under that address.
    go build -o "$PROVIDER_DIR/terraform-provider-fastly"
    go build -o "$MIGRATOR" ./cmd/fastly-tf-migrate

    cat > "$WORK_DIR/.terraformrc" << RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$PROVIDER_DIR"
  }
  direct {}
}
RC
}

write_legacy_config() {
    cp "$PACKAGE" "$PROJECT_DIR/package.tar.gz"
    cat > "$PROJECT_DIR/main.tf" << HCL
terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= $LEGACY_PROVIDER_VERSION, < 20.0.0"
    }
  }
}

provider "fastly" {}

# Fastly's package hash is not a plain file digest, so filesha512() would show a
# permanent diff against the hash the API reports.
data "fastly_package_hash" "pkg" {
  filename = "package.tar.gz"
}

resource "fastly_compute_acl" "example" {
  name = "$ACL_NAME"
}

resource "fastly_service_compute" "demo" {
  name          = "$SERVICE_NAME"
  force_destroy = true

  domain {
    name = "$SERVICE_NAME.fastly-example.com"
  }

  backend {
    address = "example.com"
    name    = "origin"
    port    = 443
  }

  package {
    filename         = "package.tar.gz"
    source_code_hash = data.fastly_package_hash.pkg.hash
  }

  resource_link {
    name        = "example"
    resource_id = fastly_compute_acl.example.id
  }
}

output "acl_id" {
  value = fastly_compute_acl.example.id
}
HCL
}

active_version() {
    api GET "/service/$1/version" | jq -er '[.[] | select(.active)] | .[0].number'
}

# Prints the link ID of every resource link on the active version that points to $2.
active_link_ids() {
    local version
    version="$(active_version "$1")"
    api GET "/service/$1/version/$version/resource" \
        | jq -r --arg acl "$2" '.[] | select(.resource_id == $acl) | .id'
}

service_id() {
    terraform show -json | jq -r --arg a "$1" \
        '.values.root_module.resources[] | select(.address==$a) | .values.id'
}

apply_legacy() {
    PHASE="legacy-apply"
    log_step "Applying legacy configuration"
    cd "$PROJECT_DIR"
    use_legacy_provider
    terraform init -input=false
    terraform apply -auto-approve -input=false
    # Persists state at the supported legacy schema version.
    terraform apply -refresh-only -auto-approve -input=false
    LEGACY_ID="$(service_id fastly_service_compute.demo)"
    if [ -z "$LEGACY_ID" ] || [ "$LEGACY_ID" = "null" ]; then
        log_error "Could not read the legacy service ID from state"
        exit 1
    fi
    LEGACY_LIFECYCLE_JSON="$(terraform show -json | jq -c --arg id "$LEGACY_ID" '
        .values.root_module.resources[]?
        | select(.address == "fastly_service_compute.demo" and .values.id == $id)
        | {force_destroy: .values.force_destroy, reuse: .values.reuse}')"
    [ -n "$LEGACY_LIFECYCLE_JSON" ] || { log_error "Legacy lifecycle attributes missing from state"; exit 1; }
    terraform state pull | jq -e --arg id "$LEGACY_ID" '
        [.resources[]? | select(.type == "fastly_service_compute" and .name == "demo")
         | .instances[]? | select(.schema_version == 0 and .attributes.id == $id)]
        | length == 1' > /dev/null \
        || { log_error "Legacy persisted Compute state must have schema version 0"; exit 1; }
    ACL_ID="$(service_id fastly_compute_acl.example)"
    if [ -z "$ACL_ID" ] || [ "$ACL_ID" = "null" ]; then
        log_error "Could not read the legacy Compute ACL ID from state"
        exit 1
    fi
    LINK_ID="$(terraform show -json | jq -r '
        .values.root_module.resources[]
        | select(.address == "fastly_service_compute.demo")
        | .values.resource_link[] | select(.name == "example") | .link_id')"
    if [ -z "$LINK_ID" ] || [ "$LINK_ID" = "null" ]; then
        log_error "Could not read the resource_link ID from state"
        exit 1
    fi
    if [ "$(active_link_ids "$LEGACY_ID" "$ACL_ID")" != "$LINK_ID" ]; then
        log_error "Active version does not link ACL $ACL_ID as $LINK_ID"
        exit 1
    fi
    LEGACY_ACTIVE_VERSION="$(active_version "$LEGACY_ID")"
    log_success "Legacy service created: $LEGACY_ID (persisted schema 0), ACL $ACL_ID linked as $LINK_ID"
}

project_snapshot() {
    (cd "$PROJECT_DIR" && find . -path ./.terraform -prune -o -type f -print | LC_ALL=C sort | xargs cksum)
}

backup_snapshot() {
    if [ -d "$BACKUP_DIR" ]; then
        (cd "$BACKUP_DIR" && find . -print | LC_ALL=C sort)
    fi
}

expect_blocked_run() {
    local code=0 rule
    "$MIGRATOR" "$@" > "$WORK_DIR/blocked-live.out" 2>&1 || code=$?
    if [ "$code" -ne 3 ]; then
        log_error "fastly-tf-migrate $* exited $code, want 3 (blocked)"
        cat "$WORK_DIR/blocked-live.out"
        exit 1
    fi
    if ! grep -Eq '(Status|Migration (dry-run|write)): BLOCKED' "$WORK_DIR/blocked-live.out"; then
        log_error "fastly-tf-migrate $* did not report BLOCKED"
        exit 1
    fi
    for rule in compute-attr-stage-true compute-attr-activate-false; do
        if ! grep -Fq "[$rule]" "$WORK_DIR/blocked-live.out"; then
            log_error "fastly-tf-migrate $* did not report $rule"
            exit 1
        fi
    done
}

# A blocked migration must leave a live project exactly as it was: no HCL,
# lock file, state or backup changes. The unsupported services exist only in
# configuration and are never applied.
expect_blocked_live_project() {
    PHASE="migrate-blocked-live"
    log_step "Migrator must refuse a live project with unsupported services"
    cd "$PROJECT_DIR"
    if [ ! -f terraform.tfstate ] || [ ! -f .terraform.lock.hcl ]; then
        log_error "Blocked-migration check needs the applied legacy project"
        exit 1
    fi
    cat > blocked_stage.tf << HCL
resource "fastly_service_compute" "blocked_stage" {
  name  = "$SERVICE_NAME-blocked-stage"
  stage = true
  domain {
    name = "$SERVICE_NAME-blocked-stage.fastly-example.com"
  }
}
HCL
    cat > blocked_activate.tf << HCL
resource "fastly_service_compute" "blocked_activate" {
  name     = "$SERVICE_NAME-blocked-activate"
  activate = false
  domain {
    name = "$SERVICE_NAME-blocked-activate.fastly-example.com"
  }
}
HCL
    local files backups
    files="$(project_snapshot)"
    backups="$(backup_snapshot)"
    expect_blocked_run analyze .
    expect_blocked_run migrate --dry-run .
    expect_blocked_run migrate --write --backup-dir "$BACKUP_DIR" .
    if [ "$files" != "$(project_snapshot)" ]; then
        log_error "Blocked migration changed project files, the lock file or state"
        exit 1
    fi
    if [ "$backups" != "$(backup_snapshot)" ]; then
        log_error "Blocked migration wrote a backup or left a migration lock"
        exit 1
    fi
    if [ -e migration.tf ]; then
        log_error "Blocked migration created migration.tf"
        exit 1
    fi
    rm -f -- blocked_stage.tf blocked_activate.tf
    log_success "Blocked migration left HCL, lock file, state and backups unchanged"
}

run_migrator() {
    PHASE="migrate"
    log_step "Running fastly-tf-migrate"
    cd "$PROJECT_DIR"
    "$MIGRATOR" analyze .
    local before
    before="$(cksum main.tf)"
    "$MIGRATOR" migrate --dry-run . | tee "$WORK_DIR/dry-run.diff"
    grep -Fxq 'Migration dry-run: READY' "$WORK_DIR/dry-run.diff" \
        || { log_error "Migration dry-run was not READY"; exit 1; }
    grep -Fxq 'Resources to move: 2' "$WORK_DIR/dry-run.diff" \
        || { log_error "Expected Compute service and Compute ACL moves"; exit 1; }
    if [ "$before" != "$(cksum main.tf)" ] || [ -e migration.tf ]; then
        log_error "Dry-run modified Terraform configuration"
        exit 1
    fi
    if ! grep -q "fastly_service_compute_auto" "$WORK_DIR/dry-run.diff"; then
        log_error "dry-run diff does not mention fastly_service_compute_auto"
        exit 1
    fi
    "$MIGRATOR" migrate --write --backup-dir "$BACKUP_DIR" .
    if ! grep -q 'resource "fastly_service_compute_auto" "demo"' main.tf; then
        log_error "main.tf was not rewritten to fastly_service_compute_auto"
        exit 1
    fi
    if grep -Fq '< 20.0.0' main.tf migration.tf 2> /dev/null; then
        log_error "Provider constraint was not raised to the GA provider"
        exit 1
    fi
    if ! grep -q "fastly_service_compute.demo" migration.tf; then
        log_error "migration.tf has no moved block"
        exit 1
    fi
    if ! grep -q 'resource "fastly_acl" "example"' main.tf \
        || ! grep -q "fastly_compute_acl.example" migration.tf; then
        log_error "fastly_compute_acl.example was not renamed to fastly_acl.example with a moved block"
        exit 1
    fi
    if grep -q 'fastly_compute_acl\.example\.' main.tf \
        || [ "$(grep -c 'fastly_acl\.example\.id' main.tf)" -ne 2 ]; then
        log_error "References to the ACL were not rewritten to fastly_acl.example"
        exit 1
    fi
    if [ -z "$(find "$BACKUP_DIR" -type f -name manifest.json -print -quit)" ]; then
        log_error "Migration recovery manifest was not created"
        exit 1
    fi
    if grep -Fq 'fastly_service_product_' migration.tf || grep -Eq '^[[:space:]]*import[[:space:]]*\{' migration.tf; then
        log_error "Product-free Compute migration generated product resources or imports"
        exit 1
    fi
    log_success "Migration written"
}

manifest_count() {
    find "$BACKUP_DIR" -type f -name manifest.json | wc -l | tr -d ' '
}

# Stopped after --write, before any Terraform run: the state still holds the
# legacy addresses. Re-running every migrator step must change nothing.
resume_after_write() {
    PHASE="resume-after-write"
    log_step "Resuming after migrate --write"
    cd "$PROJECT_DIR"
    local files manifests
    files="$(cksum main.tf migration.tf)"
    manifests="$(manifest_count)"
    "$MIGRATOR" analyze . > "$WORK_DIR/analyze-resume.txt"
    "$MIGRATOR" migrate --dry-run . > "$WORK_DIR/dry-run-resume.txt"
    if ! grep -Fxq 'Resources to move: 0' "$WORK_DIR/dry-run-resume.txt" \
        || ! grep -Fxq 'Files to change: 0' "$WORK_DIR/dry-run-resume.txt"; then
        log_error "Resumed dry-run proposes further moves or HCL changes"
        cat "$WORK_DIR/dry-run-resume.txt"
        exit 1
    fi
    "$MIGRATOR" migrate --write --backup-dir "$BACKUP_DIR" . > "$WORK_DIR/write-resume.txt"
    if ! grep -Fq 'Migration complete: no changes necessary.' "$WORK_DIR/write-resume.txt"; then
        log_error "Resumed migrate --write was not a no-op"
        cat "$WORK_DIR/write-resume.txt"
        exit 1
    fi
    if [ "$files" != "$(cksum main.tf migration.tf)" ]; then
        log_error "Resumed migrate --write modified the migrated configuration"
        exit 1
    fi
    if [ "$manifests" != "$(manifest_count)" ]; then
        log_error "Resumed migrate --write created another recovery backup"
        exit 1
    fi
    log_success "Resumed after --write: analyze, dry-run and write are no-ops"
}

plan_summary() {
    jq -S '[.resource_changes[]? | {address, previous_address, actions: .change.actions,
        importing: (.change.importing != null)}] | sort_by(.address)' "$1"
}

provider_calls() {
    grep -a -E -o 'http\.Request \(dump\): \\?"[A-Z]+ [^ ]+' "$1" |
        sed -E 's/^.*"([A-Z]+ )/\1/' | sort -u || true
}

assert_no_fastly_writes() {
    local calls unsafe
    calls="$(provider_calls "$1")"
    if ! grep -q -E '^(GET|HEAD) /service/' <<< "$calls"; then
        log_error "No service GET/HEAD captured; provider HTTP audit was not active"
        exit 1
    fi
    unsafe="$(awk '$1 !~ /^(GET|HEAD)$/ && $2 ~ /^\/(service|enabled-products|resources)\// {print}' <<< "$calls")"
    if [ -n "$unsafe" ]; then
        log_error "Provider made mutating service, product or resource API requests during migration:"
        echo "$unsafe"
        exit 1
    fi
    log_success "Provider trace has service reads but no mutating service, product or resource requests"
}

plan_and_apply_ga() {
    PHASE="ga-plan"
    log_step "Switching to the dual-model provider"
    cd "$PROJECT_DIR"
    use_ga_provider
    # The migrator raises the constraint to >= 20.0.0, which init would try to resolve from the
    # registry, and no 20.x release exists yet. The local build is served via dev_overrides, so
    # skip init and drop the stale legacy lock entry. Re-add init once 20.x is published.
    rm -f .terraform.lock.hcl
    terraform validate

    local trace="$WORK_DIR/migration-provider-trace.log"
    : > "$trace"
    export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$trace"

    terraform plan -out="$WORK_DIR/migrate.plan" -input=false
    terraform show -json "$WORK_DIR/migrate.plan" > "$WORK_DIR/migrate.plan.json"
    local plan_json="$WORK_DIR/migrate.plan.json"

    if [ "$MIGRATION_RESUME" = true ]; then
        # Stopped after saving the plan: discard it and plan again.
        PHASE="resume-replan"
        log_step "Resuming after a discarded plan"
        plan_summary "$WORK_DIR/migrate.plan.json" > "$WORK_DIR/plan-summary.json"
        rm -f -- "$WORK_DIR/migrate.plan"
        terraform plan -out="$WORK_DIR/migrate.plan" -input=false
        terraform show -json "$WORK_DIR/migrate.plan" > "$WORK_DIR/migrate-resumed.plan.json"
        if ! plan_summary "$WORK_DIR/migrate-resumed.plan.json" | diff -u "$WORK_DIR/plan-summary.json" -; then
            log_error "Replanning after an interruption changed the planned moves or actions"
            exit 1
        fi
        log_success "The new plan has the same moves and actions"
        plan_json="$WORK_DIR/migrate-resumed.plan.json"
    fi

    # Check the plan that is applied. A nested block such as resource_link
    # changes as an update to the service, so only no-op is safe.
    local unsafe
    unsafe="$(jq -r '.resource_changes[]? | select(.mode == "managed" and .change.actions != ["no-op"])
        | "\(.address): \(.change.actions | join(","))"' "$plan_json")"
    if [ -n "$unsafe" ]; then
        log_error "Migration plan changes resources instead of only moving them:"
        echo "$unsafe"
        exit 1
    fi
    jq -e '[.resource_changes[]? | select(.mode == "managed")
            | select((.address == "fastly_service_compute_auto.demo"
                      and .previous_address == "fastly_service_compute.demo")
                  or (.address == "fastly_acl.example"
                      and .previous_address == "fastly_compute_acl.example"))]
           | length == 2' "$plan_json" > /dev/null \
        || { log_error "Plan must move the service and the Compute ACL to their new addresses"; exit 1; }
    log_success "Plan moves the service and ACL with no-op actions only"

    PHASE="ga-apply"
    terraform apply -input=false "$WORK_DIR/migrate.plan"

    PHASE="ga-noop-plan"
    log_step "Final plan must be a no-op"
    local rc=0
    terraform plan -detailed-exitcode -input=false || rc=$?
    if [ $rc -ne 0 ]; then
        log_error "Final plan exit code $rc (0 = no changes, 2 = changes)"
        exit 1
    fi
    log_success "Final plan is a no-op"
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    assert_no_fastly_writes "$trace"

    local new_id
    new_id="$(service_id fastly_service_compute_auto.demo)"
    if [ "$new_id" != "$LEGACY_ID" ]; then
        log_error "Service ID changed: $LEGACY_ID -> $new_id"
        exit 1
    fi
    log_success "Service ID preserved: $new_id"

    local new_active
    new_active="$(active_version "$LEGACY_ID")"
    if [ "$new_active" != "$LEGACY_ACTIVE_VERSION" ]; then
        log_error "Active version changed: $LEGACY_ACTIVE_VERSION -> $new_active"
        exit 1
    fi
    log_success "Active version unchanged: $new_active"

    local new_acl_id
    new_acl_id="$(service_id fastly_acl.example)"
    if [ "$new_acl_id" != "$ACL_ID" ]; then
        log_error "Compute ACL ID changed: $ACL_ID -> $new_acl_id"
        exit 1
    fi
    if [ "$(terraform output -raw acl_id)" != "$ACL_ID" ]; then
        log_error "acl_id output no longer reports the original ACL"
        exit 1
    fi
    local active_links
    active_links="$(active_link_ids "$LEGACY_ID" "$ACL_ID")"
    if [ "$active_links" != "$LINK_ID" ]; then
        log_error "Active version must link ACL $ACL_ID only as $LINK_ID, found: ${active_links:-none}"
        exit 1
    fi
    log_success "ACL $ACL_ID preserved and still linked as $LINK_ID on the active version"

    terraform state list > "$WORK_DIR/new-state-addresses.txt"
    if ! grep -Fxq 'fastly_service_compute_auto.demo' "$WORK_DIR/new-state-addresses.txt" \
        || ! grep -Fxq 'fastly_acl.example' "$WORK_DIR/new-state-addresses.txt" \
        || grep -Eq '^fastly_(service_compute\.demo|compute_acl\.example)$' "$WORK_DIR/new-state-addresses.txt"; then
        log_error "State must contain only the new Compute Auto and ACL addresses"
        exit 1
    fi
    terraform show -json | jq -e --arg id "$LEGACY_ID" --argjson legacy "$LEGACY_LIFECYCLE_JSON" '
        [.values.root_module.resources[]?
         | select(.address == "fastly_service_compute_auto.demo"
             and .values.id == $id
             and .values.force_destroy == $legacy.force_destroy
             and ($legacy.reuse == null or .values.reuse == $legacy.reuse))]
        | length == 1' > /dev/null \
        || { log_error "Compute Auto state lost service ID or legacy lifecycle settings"; exit 1; }

    "$MIGRATOR" migrate --dry-run . > "$WORK_DIR/dry-run-after.txt"
    grep -Fxq 'Resources to move: 0' "$WORK_DIR/dry-run-after.txt" \
        || { log_error "Repeated migration still proposes a state move"; exit 1; }
    grep -Fxq 'Files to change: 0' "$WORK_DIR/dry-run-after.txt" \
        || { log_error "Repeated migration is not idempotent"; exit 1; }
    log_success "Migration is idempotent on rerun"
}

expect_activate_false_blocked() {
    PHASE="migrate-blocked"
    log_step "Migrator must refuse activate = false"
    local blocked="$WORK_DIR/blocked"
    mkdir -p "$blocked"
    cat > "$blocked/main.tf" << HCL
resource "fastly_service_compute" "demo" {
  name     = "$SERVICE_NAME"
  activate = false
}
HCL
    local before after
    before="$(cksum "$blocked/main.tf")"
    if "$MIGRATOR" migrate --write --backup-dir "$WORK_DIR/blocked-backups" "$blocked" > "$WORK_DIR/blocked.out" 2>&1; then
        log_error "migrate --write accepted activate = false"
        cat "$WORK_DIR/blocked.out"
        exit 1
    fi
    after="$(cksum "$blocked/main.tf")"
    if [ "$before" != "$after" ] || [ -e "$blocked/migration.tf" ]; then
        log_error "A blocked migration changed the configuration"
        exit 1
    fi
    log_success "activate = false was refused before any write"
}

main() {
    check_prerequisites
    build_binaries
    expect_activate_false_blocked
    write_legacy_config
    apply_legacy
    if [ "$MIGRATION_BLOCKED" = true ]; then
        expect_blocked_live_project
    fi
    run_migrator
    if [ "$MIGRATION_RESUME" = true ]; then
        resume_after_write
    fi
    plan_and_apply_ga

    PHASE="destroy"
    log_step "Destroying resources"
    cd "$PROJECT_DIR"
    terraform destroy -auto-approve -input=false
    log_success "Compute migration end-to-end test passed"
}

main "$@"
