#!/usr/bin/env bash
# Each invocation owns one new Config Store in an isolated Fastly test account.
set -euo pipefail
umask 077
mode=${1:-true}
case "$mode" in true|false|omitted) ;; *) exit 2 ;; esac
: "${FASTLY_API_TOKEN:?Set FASTLY_API_TOKEN for an isolated Config Store test account}"
for key in ${!TF_@} ${!FASTLY_@}; do [[ "$key" == FASTLY_API_TOKEN ]] || unset "$key"; done
root=$(cd "$(dirname "$0")/../.." && pwd -P)
work=$(mktemp -d)
name="tf_store_$(date +%s)_$$"
parent=fastly_configstore.store
child=fastly_configstore_items.example
id=""
api() { curl -fsS -H "Fastly-Key: $FASTLY_API_TOKEN" "$@"; }
cleanup() {
    local rc=$? base key code
    trap - EXIT
    if [[ -z "$id" && -s "$work/project/terraform.tfstate" ]]; then
        id=$(jq -r --arg n "$name" '.resources[] | select(.type=="fastly_configstore" and .name=="store") |
             .instances[].attributes | select(.name==$n) | .id | strings | select(test("^[a-zA-Z0-9]+$"))' \
             "$work/project/terraform.tfstate") || rc=1
    fi
    if [[ -n "$id" ]]; then
        base="https://api.fastly.com/resources/stores/config/$id"
        if api "$base" | jq -e --arg id "$id" --arg n "$name" '.id==$id and .name==$n' >/dev/null; then
            # Only remove keys created by this fixture, including after partial setup.
            for key in greeting external; do
                code=$(curl -sS -o /dev/null -w '%{http_code}' -X DELETE -H "Fastly-Key: $FASTLY_API_TOKEN" "$base/item/$key") || rc=1
                [[ "$code" == 2?? || "$code" == 404 ]] || rc=1
            done
            api -X DELETE "$base" >/dev/null || rc=1
        else
            echo "Could not confirm fixture identity for cleanup: $name ($id)" >&2
            rc=1
        fi
    fi
    if ((rc == 0)); then rm -rf -- "$work"; else echo "Private fixture and logs: $work" >&2; fi
    exit "$rc"
}
trap cleanup EXIT
mkdir "$work/project" "$work/provider" "$work/home"
cd "$root"
go build -o "$work/provider/terraform-provider-fastly" .
go build -o "$work/migrate" ./cmd/fastly-tf-migrate
# shellcheck source=../test-migration-collections/live-common.sh
source "$root/scripts/test-migration-collections/live-common.sh"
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
cd "$work/project"
export TF_CLI_CONFIG_FILE="$work/legacy.rc" FASTLY_API_KEY="$FASTLY_API_TOKEN" CHECKPOINT_DISABLE=1
sdk=${LEGACY_PROVIDER_VERSION:-10.3.0}
[[ "$sdk" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
versions "= $sdk"
printf 'resource "fastly_configstore" "store" { name = "%s" }\n' "$name" >parent.tf
ownership="manage_entries = $mode"
if [[ "$mode" == omitted ]]; then ownership=""; fi
cat >entries.tf <<HCL
resource "fastly_configstore_entries" "example" {
  store_id = fastly_configstore.store.id
  $ownership
  entries = { greeting = "fixture-private-value" }
}
HCL
terraform init -input=false
terraform apply -input=false -auto-approve -target="$parent" >"$work/setup.log"
id=$(terraform show -json | jq -er --arg n "$name" --arg p "$parent" '
    .values.root_module.resources[] | select(.address==$p and .values.name==$n) |
    .values.id | strings | select(test("^[a-zA-Z0-9]+$"))')
base="https://api.fastly.com/resources/stores/config/$id"
upsert() { api -X PUT --data-urlencode "item_value=$2" "$base/item/$1" >/dev/null; }
inventory() {
    local expected="$1"
    for _ in {1..60}; do
        if api "$base/items" | jq -e --argjson want "$expected" '
          length==($want|length) and (map({key:.item_key,value:.item_value})|from_entries)==$want' >/dev/null; then return; fi
        sleep 1
    done
    echo "Unexpected test store inventory" >&2; return 1
}
seed='{"greeting":"fixture-private-value"}'
external='{"greeting":"operator-value","external":"keep"}'
terraform apply -input=false -auto-approve >>"$work/setup.log"
inventory "$seed"
if [[ "$mode" != true ]]; then
    upsert greeting operator-value
    upsert external keep
    inventory "$external"
fi
terraform apply -input=false -refresh-only -auto-approve >>"$work/setup.log"
plan baseline
jq -e 'all(.resource_changes[]; .change.actions==["no-op"])' baseline.json >/dev/null
cp terraform.tfstate "$work/source.tfstate"
cp parent.tf "$work/parent.tf"
export HOME="$work/home"
migrate_offline analyze . >"$work/cli.log" 2>&1
migrate_offline migrate --dry-run . >>"$work/cli.log" 2>&1
migrate_offline migrate --write . <<<forget >>"$work/cli.log" 2>&1
if grep -Fq fixture-private-value "$work/cli.log"; then echo 'Value leaked in CLI output' >&2; exit 1; fi
cmp parent.tf "$work/parent.tf"
cmp terraform.tfstate "$work/source.tfstate"
[[ ! -e "$work/terraform-invoked" ]]
grep -Fq '>= 20.0.0' versions.tf
rm -- .terraform.lock.hcl
unset FASTLY_API_KEY
export TF_CLI_CONFIG_FILE="$work/target.rc"
managed=false
require_items=no
if [[ "$mode" == true ]]; then managed=true; require_items=yes; fi
trace_start "$work/migration.trace"
terraform validate
for pass in first resumed; do
    plan "$pass"
    jq -e --arg id "$id" --arg name "$name" --argjson items "$seed" --argjson managed "$managed" \
        -f "$root/scripts/test-migration-configstore-entries/assert-plan.jq" "$pass.json" >/dev/null
done
apply resumed
terraform plan -input=false -detailed-exitcode >"$work/final.log"
check_read_trace "/resources/stores/config/$id" /items "$require_items"
terraform show -json | jq -e --arg p "$parent" --arg c "$child" --arg id "$id" --argjson seed "$seed" --argjson m "$managed" '
    INDEX(.values.root_module.resources[]; .address) |
    .[$p].values.id==$id and
    (if $m then length==2 and .[$c].values=={id:($id+"/items"),store_id:$id,items:$seed} else length==1 end)' >/dev/null
if [[ "$managed" == true ]]; then
    inventory "$seed"
    upsert external keep
    upsert greeting operator-value
    inventory "$external"
    plan repair
    jq -e --arg c "$child" --argjson seed "$seed" '
      (.resource_changes|length)==2 and all(.resource_changes[];
      if .address==$c then .change.actions==["update"] and .change.after.items==$seed and
      .change.before.items=={"greeting":"operator-value"} else .change.actions==["no-op"] end)' repair.json >/dev/null
    apply repair
    inventory '{"greeting":"fixture-private-value","external":"keep"}'
    rm -- entries.tf migration.tf
    plan remove
    jq -e --arg c "$child" '(.resource_changes|length)==2 and all(.resource_changes[];
        if .address==$c then .change.actions==["delete"] else .change.actions==["no-op"] end)' remove.json >/dev/null
    apply remove
    inventory '{"external":"keep"}'
else
    inventory "$external"
    upsert external changed
    inventory '{"greeting":"operator-value","external":"changed"}'
    plan ordinary
    jq -e '(.resource_changes|length)==1 and .resource_changes[0].change.actions==["no-op"]' ordinary.json >/dev/null
    apply ordinary
    inventory '{"greeting":"operator-value","external":"changed"}'
fi
terraform plan -input=false -detailed-exitcode >"$work/final.log"
echo "Verified $mode Config Store migration, original store ID, remote inventory and final no-op."
