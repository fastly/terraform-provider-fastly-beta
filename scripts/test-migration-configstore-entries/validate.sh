#!/usr/bin/env bash
# Real Terraform with synthetic SDKv2 state and a GET-only loopback Fastly API.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd -P)
fixture="$root/internal/migration/migrate/testdata/configstore_entries"
for key in ${!TF_@} ${!FASTLY_@}; do unset "$key"; done
work=$(mktemp -d)
pid=""
cleanup() {
    if [[ -n "$pid" ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
    rm -rf -- "$work"
}
trap cleanup EXIT
mkdir "$work/provider" "$work/home"
cd "$root"
go build -o "$work/provider/terraform-provider-fastly" .
go build -o "$work/migrate" ./cmd/fastly-tf-migrate
go build -o "$work/mock" ./scripts/test-migration-compute-acl-entries/testdata/mock.go
cd "$work"
./mock > requests.log &
pid=$!
for _ in {1..100}; do [[ -s endpoint ]] && break; sleep 0.05; done
endpoint=$(cat endpoint)
[[ "$endpoint" =~ ^https://127[.]0[.]0[.]1:[0-9]+$ ]]
export SSL_CERT_FILE="$work/cert.pem" HOME="$work/home" TF_CLI_CONFIG_FILE="$work/target.rc" CHECKPOINT_DISABLE=1
cat >target.rc <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$work/provider"
  }
  direct {}
}
RC
items='{"greeting":"fixture-private-value","blank":""}'
write_state() {
    jq -n --argjson managed "$1" --argjson items "$items" '
      def resource($t;$n;$v;$deps): {type:$t,name:$n,mode:"managed",
        provider:"provider[\"registry.terraform.io/fastly/fastly\"]",
        instances:[{schema_version:0,attributes:$v,dependencies:$deps,sensitive_attributes:[]}]};
      {version:4,terraform_version:"1.9.8",serial:1,lineage:"84518844-945c-49af-9ade-a245aa4fa010",
       outputs:{},resources:[
         resource("fastly_configstore";"store";{id:"abc123",name:"migration_store",force_destroy:false};[]),
         resource("fastly_configstore_entries";"example";{id:"abc123/entries",store_id:"abc123",manage_entries:$managed,
           entries:(if $managed then $items else {} end)};["fastly_configstore.store"])]}'
}
reject() {
    local message="$1"
    shift
    if terraform plan -input=false -no-color "$@" >invalid.log 2>&1; then
        echo "Expected rejection: $message" >&2; return 1
    fi
    grep -Fq "$message" invalid.log || { cat invalid.log >&2; return 1; }
}
for mode in true false omitted; do
    mkdir "$work/$mode"
    cd "$work/$mode"
    case "$mode" in
        true) cp "$fixture/managed.tf" main.tf ;;
        false) sed 's/manage_entries = true/manage_entries = false/' "$fixture/managed.tf" >main.tf ;;
        omitted) sed '/manage_entries = true/d' "$fixture/managed.tf" >main.tf ;;
    esac
    cp "$root/internal/migration/migrate/testdata/compute_acl_entries/before/.terraform.lock.hcl" .
    (
      export PATH="$root/internal/migration/cli/testdata/acl" ACL_TEST_LOG="$work/terraform-invoked"
      "$work/migrate" analyze .
      "$work/migrate" migrate --dry-run .
      "$work/migrate" migrate --write . <<<forget
      "$work/migrate" migrate --write . </dev/null
    ) >cli.log 2>&1 || { cat cli.log >&2; exit 1; }
    [[ ! -e "$work/terraform-invoked" ]]
    if grep -Fq fixture-private-value cli.log; then echo 'Config Store value appeared in CLI output' >&2; exit 1; fi
    grep -Fq '>= 20.0.0' migration.tf
    rm -- .terraform.lock.hcl
    cat > provider.tf <<HCL
provider "fastly" {
  api_endpoint = "$endpoint"
  api_token = "offline-only"
}
HCL
    terraform validate
    managed=false
    if [[ "$mode" == true ]]; then managed=true; fi
    write_state "$managed" >legacy.json
    jq '.resources[0].instances[0].attributes.force_destroy=true' legacy.json >terraform.tfstate
    reject 'Unsupported Config Store deletion policy'
    if [[ "$mode" == true ]]; then
        cmp main.tf "$fixture/after.tf"
        cmp migration.tf "$fixture/moved.tf"
        write_state false >terraform.tfstate
        reject 'Cannot migrate fastly_configstore_entries'
        jq 'del(.resources[1].instances[0].attributes.entries.blank)' legacy.json >terraform.tfstate
        reject 'Config Store changed during migration'
        cp legacy.json terraform.tfstate
        reject 'Unsafe Config Store migration' -refresh=false
        sed 's/fixture-private-value/edited/' "$fixture/after.tf" >main.tf
        reject 'Unsafe Config Store migration'
        cp "$fixture/after.tf" main.tf
    else
        cmp main.tf "$fixture/parent.tf"
        cmp migration.tf "$fixture/forgotten.tf"
        write_state true >terraform.tfstate
        reject 'Cannot forget Config Store entries'
        jq '.resources[1].instances[0].attributes.entries={"key":"stale"}' legacy.json >terraform.tfstate
        reject 'Cannot forget Config Store entries'
    fi
    cp legacy.json terraform.tfstate
    for pass in first retry; do
        terraform plan -input=false -out=move.plan >plan.log
        terraform show -json move.plan | jq -e --arg id abc123 --arg name migration_store \
            --argjson items "$items" --argjson managed "$managed" \
            -f "$root/scripts/test-migration-configstore-entries/assert-plan.jq" >/dev/null
    done
    terraform apply -input=false move.plan >apply.log
    terraform plan -input=false -detailed-exitcode >final.log
    jq -e --argjson m "$managed" '
      (.resources|length)==(if $m then 2 else 1 end) and
      any(.resources[]; .type=="fastly_configstore" and .instances[0].attributes.id=="abc123")' terraform.tfstate >/dev/null
done
# Existing Framework v0 parents omitted the SDKv2 force_destroy field.
jq 'del(.resources[1],.resources[0].instances[0].attributes.force_destroy)' legacy.json >terraform.tfstate
terraform plan -input=false -detailed-exitcode >native.log
awk '$0=="GET /resources/stores/config/abc123" {parent=1;next}
     $0=="GET /resources/stores/config/abc123/items" {items=1;next}
     {bad=1} END {exit !(parent && items && !bad)}' "$work/requests.log"
echo "Verified managed, false and omitted Config Store migrations with only local GET requests."
