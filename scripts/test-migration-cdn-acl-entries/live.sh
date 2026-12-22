#!/usr/bin/env bash
# Each case creates one disposable VCL service in the isolated test account.
set -euo pipefail
umask 077
mode=${1:-true}
case "$mode" in true|false|omitted) ;; *) exit 2 ;; esac
: "${FASTLY_API_TOKEN:?Set FASTLY_API_TOKEN for an isolated test account with VCL service access}"
sdk=${LEGACY_PROVIDER_VERSION:-10.3.0}
[[ "$sdk" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
for key in ${!TF_@} ${!FASTLY_@}; do [[ "$key" == FASTLY_API_TOKEN ]] || unset "$key"; done
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
name="tf-test-cdn-entries-$(date +%s)-${work##*.}"
name=${name,,}
original_home=$HOME
cleanup() {
    local rc=$?
    trap - EXIT
    export HOME="$original_home"
    unset TF_LOG TF_LOG_PATH FASTLY_DEBUG_MODE
    if [[ -f "$work/project/terraform.tfstate" ]]; then
        (cd "$root" && go run ./scripts/cleanup-test-services -prefix "$name") || rc=1
    fi
    if ((rc==0)); then rm -rf -- "$work"; else echo "Private fixture for $name retained at $work" >&2; fi
    exit "$rc"
}
trap cleanup EXIT
mkdir "$work/project" "$work/home" "$work/provider"
cd "$root"
go build -o "$work/migrate" ./cmd/fastly-tf-migrate
go build -o "$work/provider/terraform-provider-fastly" .
fixtures="$root/internal/migration/migrate/testdata"
# shellcheck source=../test-migration-collections/live-common.sh
source "$root/scripts/test-migration-collections/live-common.sh"
cd "$work/project"
cat >"$work/legacy.rc" <<'RC'
provider_installation {
  direct {}
}
RC
cat >"$work/target.rc" <<RC
provider_installation {
  dev_overrides { "fastly/fastly" = "$work/provider" }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$work/legacy.rc" FASTLY_API_KEY="$FASTLY_API_TOKEN" CHECKPOINT_DISABLE=1 TF_VAR_service_name="$name"
versions "= $sdk"
# The shared fixture's example.com domain cannot be claimed by the test account.
sed 's/^\( *name *= *\"[^\"]*\)\.example\.com\"$/\1.fastly-example.com\"/' \
    "$fixtures/traffic/cdn_containers/legacy.tf" >service.tf
sed "s/manage_entries = true/manage_entries = $mode/; /manage_entries = omitted/d" "$fixtures/cdn_acl_entries/managed.tf" >entries.tf
terraform init -input=false
terraform apply -input=false -auto-approve -target=fastly_service_vcl.demo >"$work/setup.log"
service=$(terraform show -json | jq -er --arg n "$name" '.values.root_module.resources[] |
    select(.address=="fastly_service_vcl.demo" and .values.name==$n) | .values.id | select(test("^[a-zA-Z0-9]+$"))')
acl=$(terraform output -json acl_ids | jq -er '.z_blocked | select(test("^[a-zA-Z0-9]+$"))')
base="https://api.fastly.com/service/$service/acl/$acl"
api() { curl -fsS -H "Fastly-Key: $FASTLY_API_TOKEN" "$@"; }
inventory() {
    api "$base/entries" | jq -ce '
        def flag: if IN(true,1,"1","true") then true elif IN(false,0,"0","false",null) then false else error("unexpected negation") end;
        map({id,ip,subnet:(.subnet|tonumber),negated:(.negated|flag),comment:(if (.comment//"")=="" then null else .comment end)}) | sort_by(.id)'
}
# Compare the complete inventory, including generated entry IDs.
await_inventory() {
    for _ in {1..45}; do
        if inventory | jq -e --argjson want "$1" '.==($want|sort_by(.id))' >/dev/null; then return; fi
        sleep 1
    done
    echo 'Fastly entry inventory differs from the expected IDs or values' >&2; return 1
}
terraform apply -input=false -auto-approve >>"$work/setup.log"
for _ in {1..45}; do
    entries=$(inventory)
    if jq -e 'length==2' <<<"$entries" >/dev/null; then break; fi
    sleep 1
done
jq -e 'length==2 and all(.[]; .id|strings|length>0) and
    any(.[]; .ip=="192.0.2.0" and .subnet==24 and .negated and .comment=="migration-test") and
    any(.[]; .ip=="2001:db8::" and .subnet==64 and .negated==false and .comment==null)' <<<"$entries" >/dev/null
seed_id=$(jq -er '.[] | select(.ip=="192.0.2.0").id | select(test("^[a-zA-Z0-9]+$"))' <<<"$entries")
change_outside() {
    api -X PATCH --data-urlencode comment=operator "$base/entry/$seed_id" >/dev/null
    extra_id=$(api --data-urlencode ip=198.51.100.0 --data-urlencode subnet=24 --data-urlencode comment=external "$base/entry" |
        jq -er '.id|select(test("^[a-zA-Z0-9]+$"))')
    extra=$(jq -nc --arg id "$extra_id" '{id:$id,ip:"198.51.100.0",subnet:24,negated:false,comment:"external"}')
    drift=$(jq -c --arg id "$seed_id" --argjson extra "$extra" 'map(if .id==$id then .comment="operator" else . end)+[$extra]' <<<"$entries")
    await_inventory "$drift"
}
before="$entries"
if [[ "$mode" != true ]]; then change_outside; before="$drift"; fi
terraform apply -refresh-only -input=false -auto-approve >>"$work/setup.log"
terraform plan -input=false -detailed-exitcode >"$work/baseline.log"
cp terraform.tfstate "$work/original.tfstate"
export HOME="$work/home"
migrate_offline analyze .
migrate_offline migrate --dry-run .
migrate_offline migrate --write . <<<forget
cmp terraform.tfstate "$work/original.tfstate"
[[ ! -e "$work/terraform-invoked" ]]
rm -- .terraform.lock.hcl
unset FASTLY_API_KEY
export TF_CLI_CONFIG_FILE="$work/target.rc"
trace_start "$work/migration.trace"
terraform validate
for pass in first resumed; do
    plan "$pass"
    jq -e --arg mode "$mode" --arg service "$service" --arg acl "$acl" --argjson entries "$entries" \
        -f "$root/scripts/test-migration-cdn-acl-entries/check-plan.jq" "$pass.json" >/dev/null
done
apply resumed
terraform plan -input=false -detailed-exitcode >"$work/final.log"
check_read_trace "/service/$service/details" "" no
if [[ "$mode" == true ]]; then grep -Fq "/service/$service/acl/$acl/entries" "$work/migration.trace"; fi
await_inventory "$before"
if [[ "$mode" == true ]]; then
    change_outside
    plan repair
    child=fastly_service_cdn_acl_entries.members
    jq -e --arg c "$child" 'all(.resource_changes[]; .change.actions==(if .address==$c then ["update"] else ["no-op"] end)) and
       any(.resource_changes[]; .address==$c)' repair.json >/dev/null
    apply repair
    repaired=$(jq -c --argjson extra "$extra" '.+[$extra]' <<<"$entries")
    await_inventory "$repaired"
    rm -- entries.tf
    plan remove
    jq -e --arg c "$child" 'any(.resource_changes[]; .address==$c) and all(.resource_changes[];
        .change.actions==(if .address==$c then ["delete"] else ["no-op"] end))' remove.json >/dev/null
    apply remove
    await_inventory "[$extra]"
else
    plan ordinary
    jq -e '(.resource_changes|length)==1 and .resource_changes[0].change.actions==["no-op"]' ordinary.json >/dev/null
    apply ordinary
    await_inventory "$before"
fi
terraform plan -input=false -detailed-exitcode >"$work/final.log"
echo "[INFO] Verified $mode CDN ACL migration, read-only handoff, remote entry identities and final no-op."
