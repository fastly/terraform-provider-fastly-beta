#!/usr/bin/env bash
# Exercise the state moves on one test-owned Compute ACL.
set -euo pipefail
umask 077
mode=${1:-true}
case "$mode" in
    true|false|omitted) ;;
    *) echo "usage: $0 [true|false|omitted]" >&2; exit 2 ;;
esac
: "${FASTLY_API_TOKEN:?Set FASTLY_API_TOKEN for an isolated Compute ACL test account}"
root=$(cd "$(dirname "$0")/../.." && pwd)
for cmd in go terraform jq curl; do command -v "$cmd" >/dev/null; done
# Do not inherit plan arguments, workspaces, endpoints, or backend overrides.
for key in ${!TF_@} ${!FASTLY_@}; do
    [[ "$key" == FASTLY_API_TOKEN ]] || unset "$key"
done
work=$(mktemp -d)
name="tf_acl_$(date +%s)_$$"
id=""
owned='192.0.2.0/24'
external='198.51.100.0/24'
parent=fastly_acl.example
child=fastly_acl_entries.members
api() { curl -fsS -H "Fastly-Key: $FASTLY_API_TOKEN" "$@"; }
cleanup() {
    local rc=$?
    trap - EXIT
    if [[ -z "$id" && -s "$work/project/terraform.tfstate" ]]; then
        id=$(jq -r --arg name "$name" '
          .resources[] | select(.type=="fastly_compute_acl" and .name=="example") |
          .instances[].attributes | select(.name==$name) | .id | strings |
          select(test("^[a-zA-Z0-9]+$"))' "$work/project/terraform.tfstate") || rc=1
    fi
    if [[ -n "$id" ]]; then api -X DELETE "https://api.fastly.com/resources/acls/$id" >/dev/null || rc=1; fi
    if (( rc == 0 )); then rm -rf -- "$work"; else echo "Private fixture and logs: $work" >&2; fi
    exit "$rc"
}
trap cleanup EXIT
mkdir "$work/project" "$work/provider" "$work/home"
(cd "$root" && go build -o "$work/provider/terraform-provider-fastly" . && go build -o "$work/migrate" ./cmd/fastly-tf-migrate)
cat > "$work/legacy.rc" <<'RC'
provider_installation {
  direct {}
}
RC
cat > "$work/target.rc" <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$work/provider"
  }
  direct {}
}
RC
versions() {
    cat >versions.tf <<HCL
terraform {
  required_version = ">= 1.9.0"
  required_providers {
    fastly = { source = "fastly/fastly", version = "$1" }
  }
}
HCL
}
plan() {
    terraform plan -input=false -out="$1.plan" >>"$work/terraform.log"
    terraform show -json "$1.plan" > "$1.json"
    jq -e '.errored != true and .complete != false and (.deferred_changes | length == 0)' "$1.json" >/dev/null
}
apply() { terraform apply -input=false "$1.plan" >>"$work/terraform.log"; }
# Run the actual CLI without credentials or a usable Terraform executable.
migrate_offline() (
    unset FASTLY_API_TOKEN FASTLY_API_KEY TF_CLI_CONFIG_FILE
    export PATH="$root/internal/migration/cli/testdata/acl" ACL_TEST_LOG="$work/terraform-invoked"
    "$work/migrate" "$@"
)
trace_start() { export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$1"; }
trace_end() {
    local trace="$TF_LOG_PATH"
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    awk -v path="/resources/acls/$id" -v require_entries="${1:-yes}" '
          /Fastly --> / {line=$0; sub(/^.*Fastly --> /,"",line)}
          /http\.Request \(dump\): / {line=$0; sub(/^.*http\.Request \(dump\): [^A-Z]*/,"",line)}
          !length(line) {next}
          { $0=line; line=""; sub(/^https:\/\/api\.fastly\.com/,"",$2); sub(/[":]+$/,"",$2) }
          $1 !~ /^(GET|HEAD)$/ {unsafe=1}
          $1=="GET" && $2==path {parent=1}
          $1=="GET" && ($2==path"/entries" || index($2,path"/entries?")==1) {entries=1}
          END {exit !(parent && (require_entries == "no" || entries) && !unsafe)}' "$trace"
}
change_entry() {
    jq -nc --arg op "$1" --arg k "$2" --arg a "$3" '{entries:[{op:$op,prefix:$k,action:$a}]}' |
        api -X PATCH -H 'Content-Type: application/json' --data-binary @- "$url" >/dev/null
}
wait_entries() {
    local expected="$1" response
    for ((i=0; i<60; i++)); do
        response=$(api "$url")
        # This test owns a two-entry fixture. Reject partial inventories.
        if jq -e --argjson want "$expected" '
           ((.meta.next_cursor // "") == "") and (.entries|length) == ($want|length) and
           (.entries | map({key:.prefix,value:.action}) | from_entries) == $want' <<<"$response" >/dev/null; then return; fi
        sleep 1
    done
    echo "Unexpected ACL inventory" >&2
    return 1
}
cd "$work/project"
export TF_CLI_CONFIG_FILE="$work/legacy.rc" FASTLY_API_KEY="$FASTLY_API_TOKEN"
sdk_version="${LEGACY_PROVIDER_VERSION:-10.3.0}"
[[ "$sdk_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
versions "= $sdk_version"
ownership="manage_entries = $mode"
if [[ "$mode" == omitted ]]; then ownership=""; fi
cat > acl.tf <<HCL
resource "fastly_compute_acl" "example" { name = "$name" }
resource "fastly_compute_acl_entries" "members" {
  compute_acl_id = fastly_compute_acl.example.id
  $ownership
  entries = { "$owned" = "BLOCK" }
}
HCL
terraform init -input=false
# Capture the fixture ID before creating its entries, including on later failures.
terraform apply -auto-approve -input=false -target=fastly_compute_acl.example
id=$(terraform show -json | jq -er --arg n "$name" '
    .values.root_module.resources[] | select(.address=="fastly_compute_acl.example" and .values.name==$n) |
    .values.id | strings | select(test("^[a-zA-Z0-9]+$"))')
terraform apply -auto-approve -input=false
url="https://api.fastly.com/resources/acls/$id/entries"
wait_entries "{\"$owned\":\"BLOCK\"}"
if [[ "$mode" != true ]]; then
    # Prove the seed no longer describes the live ACL before collecting evidence.
    change_entry update "$owned" ALLOW
    change_entry create "$external" BLOCK
    wait_entries "{\"$owned\":\"ALLOW\",\"$external\":\"BLOCK\"}"
fi
terraform apply -refresh-only -auto-approve -input=false
plan baseline
jq -e 'all(.resource_changes[]; .change.actions == ["no-op"])' baseline.json >/dev/null
cp terraform.tfstate "$work/legacy.tfstate"
# Use the normal CLI backup location in an isolated home.
export HOME="$work/home"
if [[ "$mode" != true ]]; then
    # shellcheck source=unmanaged.sh
    source "$root/scripts/test-migration-compute-acl-entries/unmanaged.sh"
    verify_unmanaged_migration
    exit 0
fi
migrate_offline analyze .
cp acl.tf "$work/original.tf"
migrate_offline migrate --dry-run . > "$work/preview.log"
grep -Fq 'externally added prefixes will remain unmanaged' "$work/preview.log"
cmp acl.tf "$work/original.tf"
migrate_offline migrate --write .
[[ ! -e "$work/terraform-invoked" ]]
cmp "$work/legacy.tfstate" terraform.tfstate
grep -Fq '>= 20.0.0' versions.tf
# The configured target is the locally built provider at the production address.
rm -- .terraform.lock.hcl
unset FASTLY_API_KEY
export TF_CLI_CONFIG_FILE="$work/target.rc"
trace_start "$work/target-trace.log"
terraform validate
verify_move() {
    jq -e --arg p "$parent" --arg c "$child" --arg id "$id" --arg n "$name" --arg k "$owned" '
        (.resource_changes | length == 2) and
        all(.resource_changes[]; .change.actions == ["no-op"] and .change.importing == null) and
        (INDEX(.resource_changes[]; .address) |
         .[$p].previous_address == "fastly_compute_acl.example" and
         .[$c].previous_address == "fastly_compute_acl_entries.members" and
         .[$p].change.after == {id:$id, name:$n} and
         .[$c].change.after == {id:($id+"/entries"), acl_id:$id, entries:{($k):"BLOCK"}})' "$1" >/dev/null
}
plan first
verify_move first.json
# Simulate interruption before apply. Replan against the same workspace.
plan resumed
verify_move resumed.json
apply resumed
terraform plan -input=false -detailed-exitcode
trace_end
terraform show -json | jq -e --arg p "$parent" --arg c "$child" --arg id "$id" --arg k "$owned" '
  INDEX(.values.root_module.resources[]; .address) |
  length == 2 and .[$p].values.id == $id and .[$c].values.acl_id == $id and
  .[$c].values.entries == {($k):"BLOCK"}' >/dev/null
wait_entries "{\"$owned\":\"BLOCK\"}"

# Ordinary refresh and a repair apply must leave the independent prefix alone.
change_entry create "$external" ALLOW
wait_entries "{\"$owned\":\"BLOCK\",\"$external\":\"ALLOW\"}"
change_entry update "$owned" ALLOW
wait_entries "{\"$owned\":\"ALLOW\",\"$external\":\"ALLOW\"}"
plan repair
jq -e --arg p "$parent" --arg c "$child" --arg k "$owned" '
    (.resource_changes|length)==2 and (INDEX(.resource_changes[]; .address) |
    .[$p].change.actions==["no-op"] and (.[$c].change | .actions==["update"] and
    .before.entries=={($k):"ALLOW"} and .after.entries=={($k):"BLOCK"}))' repair.json >/dev/null
apply repair
wait_entries "{\"$owned\":\"BLOCK\",\"$external\":\"ALLOW\"}"
terraform plan -input=false -detailed-exitcode
printf 'resource "fastly_acl" "example" { name = "%s" }\n' "$name" > acl.tf
# The test has finished exercising the historical moves. Only the parent remains.
rm -- migration.tf
plan remove
jq -e --arg p "$parent" --arg c "$child" --arg k "$owned" '
   (.resource_changes|length)==2 and (INDEX(.resource_changes[]; .address) |
   .[$p].change.actions==["no-op"] and (.[$c].change | .actions==["delete"] and .before.entries=={($k):"BLOCK"}))' remove.json >/dev/null
apply remove
wait_entries "{\"$external\":\"ALLOW\"}"
terraform plan -input=false -detailed-exitcode
echo "[INFO] Verified both state moves and declared-prefix ownership"
