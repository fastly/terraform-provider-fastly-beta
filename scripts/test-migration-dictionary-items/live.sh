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
name="tf-test-dict-items-$(date +%s)-${work##*.}"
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
sed "s/manage_items = true/manage_items = $mode/; /manage_items = omitted/d" "$fixtures/dictionary_items/managed.tf" >entries.tf
terraform init -input=false
terraform apply -input=false -auto-approve -target=fastly_service_vcl.demo >"$work/setup.log"
service=$(terraform show -json | jq -er --arg n "$name" '.values.root_module.resources[] |
    select(.address=="fastly_service_vcl.demo" and .values.name==$n) | .values.id | select(test("^[a-zA-Z0-9]+$"))')
dict=$(terraform output -json dictionary_ids | jq -er '.a_config | select(test("^[a-zA-Z0-9]+$"))')
base="https://api.fastly.com/service/$service/dictionary/$dict"
api() { curl -fsS -H "Fastly-Key: $FASTLY_API_TOKEN" "$@"; }
inventory() {
    for _ in {1..60}; do
        if api "$base/items" | jq -e --argjson want "$1" '
          length==($want|length) and (map({key:.item_key,value:.item_value})|from_entries)==$want' >/dev/null; then return; fi
        sleep 1
    done
    echo 'Dictionary inventory differs from the expected keys or values' >&2
    return 1
}
change_outside() {
    api -X PUT --data-urlencode item_value=operator-value "$base/item/bootstrap" >/dev/null
    api --data-urlencode item_key=external --data-urlencode item_value=keep "$base/item" >/dev/null
    inventory "$drift"
}
seed='{"bootstrap":"fixture-private-value","blank":""}'
drift='{"bootstrap":"operator-value","blank":"","external":"keep"}'
before="$seed"
terraform apply -input=false -auto-approve >>"$work/setup.log"
inventory "$seed"
if [[ "$mode" != true ]]; then change_outside; before="$drift"; fi
terraform apply -input=false -refresh-only -auto-approve >>"$work/setup.log"
terraform plan -input=false -detailed-exitcode >"$work/baseline.log"
cp terraform.tfstate "$work/original.tfstate"
export HOME="$work/home"
migrate_offline analyze . >"$work/cli.log" 2>&1
migrate_offline migrate --dry-run . >>"$work/cli.log" 2>&1
migrate_offline migrate --write . <<<forget >>"$work/cli.log" 2>&1
if grep -Fq fixture-private-value "$work/cli.log"; then echo 'Dictionary value leaked in CLI output' >&2; exit 1; fi
cmp terraform.tfstate "$work/original.tfstate"
[[ ! -e "$work/terraform-invoked" ]]
rm -- .terraform.lock.hcl
unset FASTLY_API_KEY
export TF_CLI_CONFIG_FILE="$work/target.rc"
trace_start "$work/migration.trace"
terraform validate
for pass in first resumed; do
    plan "$pass"
    jq -e --arg mode "$mode" --arg service "$service" --arg dict "$dict" --argjson items "$seed" \
        -f "$root/scripts/test-migration-dictionary-items/check-plan.jq" "$pass.json" >/dev/null
done
apply resumed
terraform plan -input=false -detailed-exitcode >"$work/final.log"
check_read_trace "/service/$service/details" "" no
inventory "$before"
child=fastly_service_dictionary_items.members
if [[ "$mode" == true ]]; then
    grep -Fq "/service/$service/dictionary/$dict/items" "$work/migration.trace"
    change_outside
    plan repair
    jq -e --arg c "$child" --argjson items "$seed" '(.resource_changes|length)==2 and all(.resource_changes[];
      if .address==$c then .change.actions==["update"] and .change.after.items==$items and
      .change.before.items=={"bootstrap":"operator-value","blank":""} else .change.actions==["no-op"] end)' repair.json >/dev/null
    apply repair
    inventory '{"bootstrap":"fixture-private-value","blank":"","external":"keep"}'
    rm -- entries.tf
    plan remove
    jq -e --arg c "$child" '(.resource_changes|length)==2 and all(.resource_changes[];
      .change.actions==(if .address==$c then ["delete"] else ["no-op"] end))' remove.json >/dev/null
    apply remove
    inventory '{"external":"keep"}'
else
    api -X PUT --data-urlencode item_value=changed "$base/item/external" >/dev/null
    plan ordinary
    jq -e '(.resource_changes|length)==1 and .resource_changes[0].change.actions==["no-op"]' ordinary.json >/dev/null
    apply ordinary
    inventory '{"bootstrap":"operator-value","blank":"","external":"changed"}'
fi
terraform plan -input=false -detailed-exitcode >"$work/final.log"
echo "[INFO] Verified $mode dictionary migration, preserved service and dictionary IDs, read-only handoff and final no-op."
