#!/usr/bin/env bash
# Exercise the scoped handoff on one test-owned Compute ACL.
set -euo pipefail
umask 077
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
    if [[ -n "$id" ]]; then api -X DELETE "https://api.fastly.com/resources/acls/$id" >/dev/null || rc=1; fi
    if (( rc == 0 )); then rm -rf -- "$work"; else echo "Private fixture and logs: $work" >&2; fi
    exit "$rc"
}
trap cleanup EXIT
mkdir "$work/project" "$work/preview" "$work/provider"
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
  required_version = ">= 1.7.0"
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
check_import() {
    jq -e --arg p "$parent" --arg c "$child" --arg id "$id" --arg n "$name" --arg k "$owned" '
      (.resource_changes | length == 2) and
      (INDEX(.resource_changes[]; .address) |
       .[$p].change as $a | .[$c].change as $b |
       $a.actions == ["no-op"] and $a.importing.id == $id and $a.after == {id:$id,name:$n} and
       $b.actions == ["no-op"] and $b.importing.id == ($id+"/entries?prefixes="+$k) and
       $b.after == {id:($id+"/entries"),acl_id:$id,entries:{($k):"BLOCK"}})' "$1" >/dev/null
}
trace_start() { export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$1"; }
trace_end() {
    local trace="$TF_LOG_PATH"
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    grep -aEo 'http\.Request \(dump\): \\?"[A-Z]+ [^ ]+' "$trace" |
        sed -E 's/^.*"([A-Z]+ )/\1/' |
        awk -v path="/resources/acls/$id" '
          $1 !~ /^(GET|HEAD)$/ {unsafe=1}
          $1=="GET" && $2==path {parent=1}
          $1=="GET" && ($2==path"/entries" || index($2,path"/entries?")==1) {entries=1}
          END {exit !(parent && entries && !unsafe)}'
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
versions '= 10.3.0'
cat > acl.tf <<HCL
resource "fastly_compute_acl" "example" { name = "$name" }
resource "fastly_compute_acl_entries" "members" {
  compute_acl_id = fastly_compute_acl.example.id
  manage_entries = true
  entries = { "$owned" = "BLOCK" }
}
HCL
terraform init -input=false
terraform apply -auto-approve -input=false
id=$(terraform show -json | jq -er --arg n "$name" '
   INDEX(.values.root_module.resources[]; .address) |
   .["fastly_compute_acl.example"].values as $a |
   select($a.name==$n and (.["fastly_compute_acl_entries.members"].values.compute_acl_id==$a.id)) |
   $a.id | strings | select(test("^[a-zA-Z0-9]+$"))')
url="https://api.fastly.com/resources/acls/$id/entries"
wait_entries "{\"$owned\":\"BLOCK\"}"
terraform apply -refresh-only -auto-approve -input=false
terraform plan -input=false -detailed-exitcode
terraform state pull > "$work/legacy.tfstate"
cp acl.tf "$work/legacy.tf"
"$work/migrate" experimental-acl-import --accept-explicit-ownership acl.tf "$id" > "$work/target.tf"
# Simulate an independent addition after the last clean legacy plan.
change_entry create "$external" ALLOW
both="{\"$owned\":\"BLOCK\",\"$external\":\"ALLOW\"}"
wait_entries "$both"
cd "$work/preview"
cp "$work/target.tf" acl.tf
versions '>= 20.0.0'
export TF_CLI_CONFIG_FILE="$work/target.rc"
trace_start "$work/preview.log"
plan preview
check_import preview.json
sed 's/"BLOCK"/"ALLOW"/' "$work/target.tf" > acl.tf
plan drift
jq -e --arg c "$child" 'any(.resource_changes[]; .address==$c and .change.actions==["update"])' drift.json >/dev/null
if check_import drift.json; then echo "Accepted a mutating import" >&2; exit 1; fi
trace_end
cd "$work/project"
export TF_CLI_CONFIG_FILE="$work/legacy.rc"
cat > acl.tf <<'HCL'
removed {
  from = fastly_compute_acl_entries.members
  lifecycle { destroy = false }
}
removed {
  from = fastly_compute_acl.example
  lifecycle { destroy = false }
}
HCL
plan forget
jq -e '([.resource_changes[].address]|sort)==["fastly_compute_acl.example","fastly_compute_acl_entries.members"] and
    all(.resource_changes[]; .change.actions==["forget"])' forget.json >/dev/null
apply forget
wait_entries "$both"
cp "$work/target.tf" acl.tf
versions '>= 20.0.0'
rm -- .terraform.lock.hcl
export TF_CLI_CONFIG_FILE="$work/target.rc"
unset FASTLY_API_KEY
trace_start "$work/import.log"
terraform validate
plan import
check_import import.json
apply import
terraform plan -input=false -detailed-exitcode
trace_end
terraform show -json | jq -e --arg p "$parent" --arg c "$child" --arg id "$id" --arg k "$owned" '
   INDEX(.values.root_module.resources[]; .address) | length==2 and .[$p].values.id==$id and
   .[$c].values.acl_id==$id and .[$c].values.entries=={($k):"BLOCK"}' >/dev/null
wait_entries "$both"
change_entry update "$owned" ALLOW
wait_entries "{\"$owned\":\"ALLOW\",\"$external\":\"ALLOW\"}"
plan repair
jq -e --arg p "$parent" --arg c "$child" --arg k "$owned" '
   (.resource_changes|length)==2 and (INDEX(.resource_changes[]; .address) |
   .[$p].change.actions==["no-op"] and (.[$c].change | .actions==["update"] and
   .before.entries=={($k):"ALLOW"} and .after.entries=={($k):"BLOCK"}))' repair.json >/dev/null
apply repair
wait_entries "$both"
terraform plan -input=false -detailed-exitcode
echo "resource \"fastly_acl\" \"example\" { name = \"$name\" }" > acl.tf
plan remove
jq -e --arg p "$parent" --arg c "$child" --arg k "$owned" '
   (.resource_changes|length)==2 and (INDEX(.resource_changes[]; .address) |
   .[$p].change.actions==["no-op"] and (.[$c].change | .actions==["delete"] and .before.entries=={($k):"BLOCK"}))' remove.json >/dev/null
apply remove
wait_entries "{\"$external\":\"ALLOW\"}"
echo "Managed prefix removed; independent prefix preserved."
