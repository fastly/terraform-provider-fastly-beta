#!/usr/bin/env bash
# Opt-in live migration test for a project that also uses another Terraform
# provider. hashicorp/random feeds Fastly service names, and a random_id keeps
# Fastly service IDs as keepers, so values flow in both directions. The
# migration must leave the other provider's requirement, provider block, lock
# entry, and resources untouched, rewrite only the Fastly references, and
# finish with no replacements and no mutating Fastly service requests.
# Creates and deletes two real services.
set -euo pipefail
umask 077

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VERSION="${LEGACY_PROVIDER_VERSION:-10.3.0}"
RANDOM_VERSION="${RANDOM_PROVIDER_VERSION:-3.6.3}"
for v in "$VERSION" "$RANDOM_VERSION"; do
    [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Use exact provider releases, got $v" >&2; exit 1; }
done
: "${FASTLY_API_TOKEN:?Set FASTLY_API_TOKEN for an isolated test account}"
for cmd in go terraform jq cksum diff; do
    command -v "$cmd" >/dev/null || { echo "Missing command: $cmd" >&2; exit 1; }
done
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tf-migrate-otherprov.XXXXXX")"
PROJECT="$WORK_DIR/project"
# A random run ID keeps concurrent runs, and their cleanup sweeps, apart. The
# Compute domain label is PREFIX, a pet name of up to 17 characters and
# -compute: at most 51 characters, under the 63-character DNS label limit.
RUN_ID="$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
PREFIX="tf-test-migother-$RUN_ID"
PHASE=build
STARTED=false
use_legacy() {
    export TF_CLI_CONFIG_FILE="$WORK_DIR/legacy.tfrc" FASTLY_API_KEY="$FASTLY_API_TOKEN"
}
use_target() {
    export TF_CLI_CONFIG_FILE="$WORK_DIR/target.tfrc"
    unset FASTLY_API_KEY
}
cleanup() {
    local status=$?
    trap - EXIT INT TERM
    unset TF_LOG TF_LOG_PATH FASTLY_DEBUG_MODE
    if (( status != 0 )); then
        echo "[ERROR] Failed in phase $PHASE ($status)" >&2
        if [[ "$STARTED" == true ]]; then
            if [[ -f "$PROJECT/terraform.tfstate" ]]; then
                if grep -Fq 'resource "fastly_service_cdn_auto"' "$PROJECT/services.tf"; then
                    use_target
                else
                    use_legacy
                fi
                (cd "$PROJECT" && terraform destroy -auto-approve -input=false) ||
                    echo "Terraform cleanup failed; attempting prefix sweep" >&2
            fi
            (cd "$REPO_ROOT" && go run ./scripts/cleanup-test-services -prefix "$PREFIX") ||
                echo "Check for remaining services named $PREFIX*" >&2
        fi
    fi
    if [[ -n "${KEEP_WORK_DIR:-}" || $status -ne 0 ]]; then
        echo "Private work directory retained: $WORK_DIR"
    else
        rm -rf -- "$WORK_DIR"
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
unset TF_LOG TF_LOG_PATH FASTLY_DEBUG_MODE TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_init TF_CLI_ARGS_plan TF_CLI_ARGS_apply TF_CLI_ARGS_destroy
mkdir -p "$PROJECT" "$WORK_DIR/provider" "$WORK_DIR/backups"
(cd "$REPO_ROOT" &&
    go build -o "$WORK_DIR/provider/terraform-provider-fastly" . &&
    go build -o "$WORK_DIR/migrator" ./cmd/fastly-tf-migrate)
cat > "$WORK_DIR/legacy.tfrc" <<'RC'
provider_installation {
  direct {}
}
RC
cat > "$WORK_DIR/target.tfrc" <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$WORK_DIR/provider"
  }
  direct {}
}
RC

PHASE=config
cd "$PROJECT"
cat > versions.tf <<HCL
terraform {
  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "= $RANDOM_VERSION"
    }
    fastly = {
      source  = "fastly/fastly"
      version = "= $VERSION"
    }
  }
}
HCL
# No Fastly references: the migrator must not touch this file.
cat > random.tf <<'HCL'
provider "random" {}
variable "test_prefix" {
  type = string
}
resource "random_pet" "suffix" {
  length = 2
}
HCL
cat > services.tf <<'HCL'
locals {
  base = "${var.test_prefix}-${random_pet.suffix.id}"
}
resource "fastly_service_vcl" "site" {
  name          = "${local.base}-vcl"
  force_destroy = true
  domain {
    name = "${local.base}-vcl.fastly-example.com"
  }
  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }
  lifecycle {
    ignore_changes = [comment]
  }
}
data "fastly_package_hash" "pkg" {
  filename = "${path.module}/package.tar.gz"
}
resource "fastly_service_compute" "app" {
  name          = "${local.base}-compute"
  force_destroy = true
  domain {
    name = "${local.base}-compute.fastly-example.com"
  }
  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }
  package {
    filename         = "${path.module}/package.tar.gz"
    source_code_hash = data.fastly_package_hash.pkg.hash
  }
}
HCL
# Fastly IDs as keepers: a changed ID would force a random_id replacement.
cat > links.tf <<'HCL'
resource "random_id" "rotation" {
  byte_length = 8
  keepers = {
    vcl     = fastly_service_vcl.site.id
    compute = fastly_service_compute.app.id
  }
}
output "identity" {
  value = {
    suffix          = random_pet.suffix.id
    rotation        = random_id.rotation.hex
    vcl_id          = fastly_service_vcl.site.id
    vcl_name        = fastly_service_vcl.site.name
    vcl_version     = fastly_service_vcl.site.active_version
    compute_id      = fastly_service_compute.app.id
    compute_name    = fastly_service_compute.app.name
    compute_version = fastly_service_compute.app.active_version
  }
}
HCL
cp "$REPO_ROOT/internal/acceptance_tests/fixtures/packages/valid.tar.gz" package.tar.gz
export TF_VAR_test_prefix="$PREFIX"

PHASE=legacy
use_legacy
terraform init -input=false
terraform version -json | jq -e --arg f "$VERSION" --arg r "$RANDOM_VERSION" '
    .provider_selections["registry.terraform.io/fastly/fastly"] == $f and
    .provider_selections["registry.terraform.io/hashicorp/random"] == $r' >/dev/null
STARTED=true
terraform apply -auto-approve -input=false
terraform apply -refresh-only -auto-approve -input=false
terraform plan -input=false -detailed-exitcode
terraform output -json identity | jq -S . > "$WORK_DIR/before.json"
jq -e '.vcl_id != "" and .compute_id != "" and .suffix != "" and .rotation != "" and
    .vcl_version >= 1 and .compute_version >= 1' "$WORK_DIR/before.json" >/dev/null
terraform state pull | jq -S '[.resources[] | select(.provider | contains("hashicorp/random")) |
    {type, name, attributes: [.instances[].attributes]}]' > "$WORK_DIR/random-before.json"

PHASE=cli
random_requirement() {
    awk '/^    random = \{/,/^    \}/' versions.tf
}
random_requirement > "$WORK_DIR/random-req-before.txt"
[[ -s "$WORK_DIR/random-req-before.txt" ]]
random_lock() {
    awk '/^provider "registry.terraform.io\/hashicorp\/random"/,/^\}/' .terraform.lock.hcl
}
random_lock > "$WORK_DIR/random-lock-before.txt"
[[ -s "$WORK_DIR/random-lock-before.txt" ]]
cp links.tf "$WORK_DIR/links-before.tf"
untouched="$(cksum random.tf package.tar.gz)"
files="$(cksum versions.tf random.tf services.tf links.tf .terraform.lock.hcl)"

"$WORK_DIR/migrator" analyze . | tee "$WORK_DIR/analyze.txt"
"$WORK_DIR/migrator" migrate --dry-run . | tee "$WORK_DIR/dry-run.txt"
grep -Fxq 'Migration dry-run: READY' "$WORK_DIR/dry-run.txt"
grep -Fxq 'Resources to move: 2' "$WORK_DIR/dry-run.txt"
[[ "$files" == "$(cksum versions.tf random.tf services.tf links.tf .terraform.lock.hcl)" ]] ||
    { echo "migrate --dry-run modified the configuration" >&2; exit 1; }
[[ ! -e migration.tf ]]
# Unchanged diff context may show random_* lines; moves and edits must not.
if grep -E '^([+-][^+-]|  \[)' "$WORK_DIR/dry-run.txt" |
    grep -Eiq '(random_pet|random_id|hashicorp/random|random =)'; then
    echo "Migration plans to move or edit the other provider's configuration" >&2
    exit 1
fi

lock="$(cksum .terraform.lock.hcl)"
"$WORK_DIR/migrator" migrate --write --backup-dir "$WORK_DIR/backups" . | tee "$WORK_DIR/write.txt"
[[ "$lock" == "$(cksum .terraform.lock.hcl)" ]] || { echo "migrate --write changed the lock file" >&2; exit 1; }
[[ "$untouched" == "$(cksum random.tf package.tar.gz)" ]] ||
    { echo "migrate --write changed a file with no Fastly references" >&2; exit 1; }
random_requirement | diff "$WORK_DIR/random-req-before.txt" - ||
    { echo "The random provider requirement changed" >&2; exit 1; }
grep -Fq 'version = ">= 20.0.0"' versions.tf
grep -Fq 'resource "fastly_service_cdn_auto" "site"' services.tf
grep -Fq 'resource "fastly_service_compute_auto" "app"' services.tf
# links.tf may differ only by the renamed Fastly resource types.
sed -e 's/fastly_service_cdn_auto\./fastly_service_vcl./g' \
    -e 's/fastly_service_compute_auto\./fastly_service_compute./g' links.tf |
    diff "$WORK_DIR/links-before.tf" - ||
    { echo "links.tf changed beyond Fastly reference rewrites" >&2; exit 1; }
if grep -Eq 'fastly_service_(vcl|compute)\.' links.tf services.tf; then
    echo "Obsolete Fastly service reference remains" >&2
    exit 1
fi
[[ -n "$(find "$WORK_DIR/backups" -type f -name manifest.json -print -quit)" ]]

PHASE=target
use_target
# The dev override stands in for the unpublished target release, so skip
# terraform init. Drop only the Fastly lock entry: Terraform ignores locks for
# overridden providers but still requires the random provider's entry.
awk '
    /^provider "registry.terraform.io\/fastly\/fastly"/ { skip = 1 }
    !skip { print }
    skip && /^\}/ { skip = 0 }
' .terraform.lock.hcl > "$WORK_DIR/lock.tmp"
mv "$WORK_DIR/lock.tmp" .terraform.lock.hcl
random_lock | diff "$WORK_DIR/random-lock-before.txt" -
terraform validate
TRACE="$WORK_DIR/migration-provider-trace.log"
: > "$TRACE"
export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$TRACE"
terraform plan -input=false -out="$WORK_DIR/move.tfplan"
terraform show -json "$WORK_DIR/move.tfplan" > "$WORK_DIR/move.json"
jq -e '
    [.resource_changes[]? | select(
        (.change.actions | all(. == "no-op" or . == "read") | not) or
        (.change.importing != null) or
        (.mode == "managed" and .change.actions != ["no-op"]))] | length == 0' "$WORK_DIR/move.json" >/dev/null ||
    { echo "Migration plan has changes beyond moves" >&2; exit 1; }
jq -e '
    [.resource_changes[]? | select(.previous_address != null) | {from: .previous_address, to: .address}] |
    sort_by(.from) == [
      {from: "fastly_service_compute.app", to: "fastly_service_compute_auto.app"},
      {from: "fastly_service_vcl.site", to: "fastly_service_cdn_auto.site"}
    ]' "$WORK_DIR/move.json" >/dev/null
jq -e '
    [.resource_changes[]? | select(.type | startswith("random_")) | {address, actions: .change.actions}] |
    sort_by(.address) == [
      {address: "random_id.rotation", actions: ["no-op"]},
      {address: "random_pet.suffix", actions: ["no-op"]}
    ]' "$WORK_DIR/move.json" >/dev/null
jq -e '[.output_changes[]? | select(.actions != ["no-op"])] | length == 0' "$WORK_DIR/move.json" >/dev/null
terraform apply -input=false "$WORK_DIR/move.tfplan"
terraform plan -input=false -detailed-exitcode
unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH

terraform output -json identity | jq -S . > "$WORK_DIR/after.json"
cmp "$WORK_DIR/before.json" "$WORK_DIR/after.json"
terraform state pull | jq -S '[.resources[] | select(.provider | contains("hashicorp/random")) |
    {type, name, attributes: [.instances[].attributes]}]' > "$WORK_DIR/random-after.json"
cmp "$WORK_DIR/random-before.json" "$WORK_DIR/random-after.json" ||
    { echo "Random provider state changed during migration" >&2; exit 1; }
calls="$(grep -a -E -o 'http\.Request \(dump\): \\?"[A-Z]+ [^ ]+' "$TRACE" |
    sed -E 's/^.*"([A-Z]+ )/\1/' | sort -u || true)"
for id in "$(jq -r '.vcl_id' "$WORK_DIR/before.json")" "$(jq -r '.compute_id' "$WORK_DIR/before.json")"; do
    awk -v id="$id" '$1 ~ /^(GET|HEAD)$/ && index($2, "/service/" id) == 1 {found=1} END {exit !found}' <<< "$calls"
done
unsafe="$(awk '$1 !~ /^(GET|HEAD)$/ && $2 ~ /^\/(service|enabled-products)(\/|$)/ {print}' <<< "$calls")"
[[ -z "$unsafe" ]] || { echo "Unexpected mutating service/product API requests: $unsafe" >&2; exit 1; }
terraform state list > "$WORK_DIR/addresses.txt"
for address in fastly_service_cdn_auto.site fastly_service_compute_auto.app random_pet.suffix random_id.rotation; do
    grep -Fxq "$address" "$WORK_DIR/addresses.txt"
done
if grep -Eq '^fastly_service_(vcl|compute)\.' "$WORK_DIR/addresses.txt"; then
    echo "Legacy state address remains" >&2
    exit 1
fi
echo "[INFO] Other provider untouched, exact moves, stable IDs and outputs, no mutating service/product requests"

PHASE=cleanup
terraform destroy -auto-approve -input=false
echo "[INFO] Other-provider migration from SDKv2 $VERSION (hashicorp/random $RANDOM_VERSION) PASSED"
