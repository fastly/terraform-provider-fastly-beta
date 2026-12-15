#!/usr/bin/env bash
# Real Terraform against the read-only service fixture. No account is required.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
cleanup() {
    if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
    rm -rf -- "$work"
}
trap cleanup EXIT
unset TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_plan TF_CLI_ARGS_apply TF_CLI_ARGS_show TF_LOG TF_LOG_PATH FASTLY_API_KEY TF_VAR_service_name
cd "$root"
fixtures="$root/internal/migration/migrate/testdata"
data="$root/scripts/test-migration-cdn-containers/testdata"
mkdir "$work/provider" "$work/home"
go build -o "$work/provider/terraform-provider-fastly" .
go build -o "$work/migrate" ./cmd/fastly-tf-migrate
go build -o "$work/mock" "$data/mock.go"
cd "$work"
./mock >requests.log &
pid=$!
for _ in {1..100}; do [[ -s endpoint ]] && break; sleep .05; done
read -r endpoint <endpoint
[[ "$endpoint" =~ ^https://127[.]0[.]0[.]1:[0-9]+$ ]]
cat >target.rc <<RC
provider_installation {
  dev_overrides { "fastly/fastly" = "$work/provider" }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$work/target.rc" HOME="$work/home" FASTLY_API_URL="$endpoint" FASTLY_API_TOKEN=offline-only SSL_CERT_FILE="$work/cert.pem" CHECKPOINT_DISABLE=1
# shellcheck source=../test-migration-collections/live-common.sh
source "$root/scripts/test-migration-collections/live-common.sh"
reject_plan() {
    local diagnostic=$1
    shift
    if terraform plan -no-color -input=false "$@" >rejected.log 2>&1; then
        echo "Terraform unexpectedly accepted an unsafe migration" >&2
        return 1
    fi
    grep -Eq "$diagnostic" rejected.log || { cat rejected.log >&2; return 1; }
}
for mode in true false omitted; do
    mkdir "$work/$mode"; cd "$work/$mode"
    cp "$fixtures/traffic/cdn_containers/legacy.tf" service.tf
    cp "$fixtures/compute_acl_entries/before/.terraform.lock.hcl" .terraform.lock.hcl
    sed "s/manage_items = true/manage_items = $mode/; /manage_items = omitted/d" "$fixtures/dictionary_items/managed.tf" >entries.tf
    migrate_offline analyze .
    migrate_offline migrate --dry-run .
    migrate_offline migrate --write . <<<forget
    rm -- .terraform.lock.hcl
    terraform validate
    items='{"bootstrap":"fixture-private-value","blank":""}'
    cq=fastly_service_dictionary_items.members
    # Cover both empty and null unmanaged maps in persisted SDKv2 state.
    jq --argjson items "$items" --arg mode "$mode" '
      .resources += [{type:"fastly_service_dictionary_items",name:"members",mode:"managed",provider:.resources[0].provider,
        instances:[{schema_version:0, attributes:{id:"SID123/D1",service_id:"SID123",dictionary_id:"D1",
          manage_items:($mode=="true"),items:(if $mode=="true" then $items elif $mode=="omitted" then null else {} end)}}]}]' "$data/legacy.tfstate.json" >original.json
    if [[ "$mode" == true ]]; then
        cp original.json terraform.tfstate
        reject_plan 'migration requires refresh|Unverified dictionary items migration' -refresh=false
        for mutation in '.items.bootstrap="drift"' 'del(.items.blank)' '.items.external="extra"'; do
            jq ".resources[-1].instances[0].attributes |= ($mutation)" original.json >terraform.tfstate
            reject_plan 'Dictionary changed during migration'
        done
        jq '.resources[-1].instances[0].attributes |= (.manage_items=false | .items={})' original.json >terraform.tfstate
        reject_plan 'Unverified dictionary items migration'
        cp original.json terraform.tfstate
        cp entries.tf saved.hcl
        sed 's/fixture-private-value/new-value/' saved.hcl >entries.tf
        reject_plan 'Unsafe Dictionary migration'
        mv saved.hcl entries.tf
    else
        jq '.resources[-1].instances[0].attributes.items={"seed":"stale"}' original.json >terraform.tfstate
        reject_plan 'Unrefreshed unmanaged dictionary items'
    fi
    if [[ "$mode" != true ]]; then
        # Core performs a forget itself. Reject a saved forget plan for the wrong ownership.
        jq --argjson items "$items" '.resources[-1].instances[0].attributes |= (.manage_items=true | .items=$items)' original.json >terraform.tfstate
        plan wrong-owner
        if jq -e --arg mode "$mode" --arg service SID123 --arg dict D1 --argjson items "$items" \
            -f "$root/scripts/test-migration-dictionary-items/check-plan.jq" wrong-owner.json >/dev/null; then
            echo 'Accepted a forget plan with managed source state' >&2; exit 1
        fi
    fi
    jq '.resources[-1].instances[0].attributes.id="other/D1"' original.json >terraform.tfstate
    reject_plan 'Incompatible legacy dictionary state'
    cp original.json terraform.tfstate
    for pass in first resumed; do
        plan "$pass"
        jq -e --arg mode "$mode" --arg service SID123 --arg dict D1 --argjson items "$items" \
            -f "$root/scripts/test-migration-dictionary-items/check-plan.jq" "$pass.json" >/dev/null
    done
    apply resumed
    terraform plan -input=false -detailed-exitcode
    if [[ "$mode" == true ]]; then
        terraform show -json | jq -e --arg addr "$cq" --argjson items "$items" '
            .values.root_module.resources[]|select(.address==$addr)|.schema_version==1 and
            .values.id=="SID123/D1" and .values.items==$items and .values.legacy_manage_items==null' >/dev/null
        # Isolate the same-type guard from the service's independent check.
        jq --slurpfile sdk original.json '(.resources[]|select(.type=="fastly_service_dictionary_items"))=$sdk[0].resources[-1]' terraform.tfstate >legacy-child.json
        cp legacy-child.json terraform.tfstate
        reject_plan 'Unverified dictionary items migration' -refresh=false
        jq '(.resources[]|select(.type=="fastly_service_dictionary_items").instances[0].attributes) |= (.manage_items=false | .items=null)' legacy-child.json >terraform.tfstate
        reject_plan 'Unverified dictionary items migration' -refresh=false
        # A refresh-only apply must not erase unmanaged ownership evidence.
        terraform apply -input=false -auto-approve -refresh-only >refresh-only.log
        reject_plan 'Unverified dictionary items migration'
        # Framework v0 already had partial ownership; a remote-only key must not be adopted.
        jq 'del(.resources[-1].instances[0].attributes.manage_items,.resources[-1].instances[0].attributes.items.blank)' original.json >terraform.tfstate
        sed -i 's/, blank = ""//' entries.tf
        plan native
        jq -e --arg c "$cq" '.resource_changes[]|select(.address==$c)|.change.actions==["no-op"] and (.change.after.items|keys)==["bootstrap"]' native.json >/dev/null
    else
        terraform state list | grep -Fxq fastly_service_cdn_auto.demo
        if terraform state list | grep -Fxq "$cq"; then exit 1; fi
    fi
done
grep -Fxq 'GET /service/SID123/dictionary/D1/items' "$work/requests.log"
awk '$1!="GET" {exit 1}' "$work/requests.log"
[[ ! -e "$work/terraform-invoked" ]]
echo '[INFO] Verified same-address dictionary upgrades, unmanaged forgets and final no-op plans against the read-only local API.'
