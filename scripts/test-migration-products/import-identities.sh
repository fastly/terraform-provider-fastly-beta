#!/usr/bin/env bash
# Exercise real imports against a loopback Fastly API and Terraform HTTP backend.
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/../.." && pwd)"
work="$(mktemp -d)"
cleanup() {
    if [[ -n "${api_pid:-}" ]]; then kill "$api_pid" 2>/dev/null || true; fi
    rm -rf -- "$work"
}
trap cleanup EXIT
unset FASTLY_API_KEY FASTLY_API_TOKEN TF_WORKSPACE TF_DATA_DIR TF_LOG TF_LOG_PATH TF_CLI_ARGS TF_CLI_ARGS_init TF_CLI_ARGS_plan TF_CLI_ARGS_apply TF_CLI_ARGS_show
for setting in ${!TF_HTTP_@}; do unset "$setting"; done
export CHECKPOINT_DISABLE=1 TF_IN_AUTOMATION=1
data="$root/scripts/test-migration-cdn-containers/testdata"
cd "$root"
mirror="$work/mirror/registry.terraform.io/fastly/fastly/20.0.0/$(go env GOOS)_$(go env GOARCH)"
mkdir -p "$mirror"
go build -o "$mirror/terraform-provider-fastly_v20.0.0" .
go build -o "$work/migrator" ./cmd/fastly-tf-migrate
go build -o "$work/mock" "$data/mock.go"
cd "$work"
./mock --state-backend >requests.log &
api_pid=$!
for _ in {1..200}; do [[ -s endpoint ]] && break; sleep .05; done
export SSL_CERT_FILE="$work/cert.pem" TF_CLI_CONFIG_FILE="$work/test.tfrc"
export FASTLY_API_URL="$(cat endpoint)" FASTLY_API_TOKEN="offline-fixture"
[[ "$FASTLY_API_URL" =~ ^https://127[.]0[.]0[.]1:[0-9]+$ ]]
cat >test.tfrc <<RC
provider_installation {
  filesystem_mirror { path = "$work/mirror" }
}
RC

run_case() {
    local backend="$1" project module keys call_meta service_meta before state_file id
    local -a backend_args
    project="$work/$backend"
    mkdir -p "$project/mod"
    cd "$project"
    if [[ "$backend" == http ]]; then
        module='module.edge[0]'
        keys='["blue","green"]'
        call_meta='count = 1'
        service_meta='for_each = toset(["blue","green"])'
    else
        module='module.edge["west"]'
        keys='[0,1]'
        call_meta='for_each = {west = true}'
        service_meta='count = 2'
    fi
    jq --arg module "$module" --argjson keys "$keys" '.outputs={} | .resources[0] |= (.module=$module |
        .provider += ".edge" | .instances[0] as $old |
        .instances=[($old | .index_key=$keys[0] | .attributes.id="SID123"),
                    ($old | .index_key=$keys[1] | .attributes.id="SID456")])' "$data/legacy.tfstate.json" >"$project/fixture.json"
    cat > main.tf <<HCL
terraform {
  required_version = ">= 1.8, < 2.0"
  required_providers {
    fastly = { source = "fastly/fastly", version = ">= 9.1.0, < 20.0.0" }
  }
}
provider "fastly" { alias = "edge" }
module "edge" {
  $call_meta
  source = "./mod"
  providers = { fastly = fastly.edge }
}
HCL
    if [[ "$backend" == http ]]; then
        printf 'terraform {\n  backend "http" {}\n}\n' >backend.tf
        state_file="$work/backend-state.json"
    else
        state_file=terraform.tfstate
    fi
    cp fixture.json "$state_file"
    cat >mod/versions.tf <<'HCL'
terraform {
  required_providers {
    fastly = { source = "fastly/fastly" }
  }
}
HCL
    awk -v meta="$service_meta" '/^output / { exit } { print } /^resource "fastly_service_vcl"/ {
        print "  " meta
        print "  product_enablement { domain_inspector = true }"
    }' "$root/internal/migration/migrate/testdata/traffic/cdn_containers/legacy.tf" >mod/main.tf
    echo 'provider "registry.terraform.io/fastly/fastly" { version = "10.3.0" }' >.terraform.lock.hcl
    before=$(wc -l <"$work/requests.log")
    "$work/migrator" analyze .
    "$work/migrator" migrate --dry-run .
    "$work/migrator" migrate --write --backup-dir "$work/backup" .
    [[ "$before" -eq $(wc -l <"$work/requests.log") ]]
    cmp fixture.json "$state_file"
    grep -Fq 'required_version = ">= 1.8, < 2.0"' main.tf
    [[ $(grep -Fc 'required_version = ">= 1.8.0"' migration.tf) == 1 ]]
    rm .terraform.lock.hcl
    backend_args=()
    if [[ "$backend" == http ]]; then backend_args+=("-backend-config=address=$FASTLY_API_URL/state"); fi
    terraform init -input=false -no-color "${backend_args[@]}"
    terraform validate -no-color
    terraform plan -input=false -no-color -out=migrate.plan
    terraform show -json migrate.plan | jq -e --arg prefix "$module." --argjson keys "$keys" '
      (.resource_changes | length)==4 and
      all(.resource_changes[]; .change.actions==["no-op"]) and
      all(.resource_changes[]; .address | startswith($prefix)) and
      ([.resource_changes[] | select(.type=="fastly_service_product_domain_inspector") |
          [.index, .change.importing.id, .change.after.service_id, .change.after.enabled]] | sort)
          == [[$keys[0],"SID123","SID123",true],[$keys[1],"SID456","SID456",true]] and
      all(.resource_changes[] | select(.type=="fastly_service_cdn_auto");
          .previous_address == (.address | sub("fastly_service_cdn_auto";"fastly_service_vcl")))' >/dev/null
    terraform apply -input=false -no-color migrate.plan
    terraform plan -input=false -no-color -detailed-exitcode
    if [[ "$backend" == http ]]; then grep -Fxq "POST /state" "$work/requests.log"; fi
    for id in SID123 SID456; do
        grep -Fxq "GET /enabled-products/v1/domain_inspector/services/$id" "$work/requests.log"
    done
    awk '$1!="GET" && !($1=="POST" && $2=="/state") {exit 1}' "$work/requests.log"
    echo "[PASS] Terraform imported both product IDs through the $backend backend, with zero Fastly writes and a final no-op plan."
}

run_case http
run_case local
