#!/usr/bin/env bash
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd -P)
fixture="$root/internal/migration/migrate/testdata/compute_acl_entries"
unmanaged="$root/internal/migration/migrate/testdata/compute_acl_unmanaged"
for cmd in go terraform jq; do command -v "$cmd" >/dev/null; done
for key in ${!TF_@} ${!FASTLY_@}; do unset "$key"; done
work=$(mktemp -d)
work=$(cd "$work" && pwd -P)
server_pid=""
cleanup() {
    if [[ -n "$server_pid" ]]; then
        kill "$server_pid" 2>/dev/null || true
        wait "$server_pid" 2>/dev/null || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
mkdir "$work/provider" "$work/project" "$work/unmanaged" "$work/home"
cd "$root"
go build -o "$work/provider/terraform-provider-fastly" .
go build -o "$work/migrator" ./cmd/fastly-tf-migrate
go build -o "$work/mock" ./scripts/test-migration-compute-acl-entries/testdata/mock.go
cd "$work"
cat > config.tfrc <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$work/provider"
  }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$work/config.tfrc" CHECKPOINT_DISABLE=1
# The CLI must work in an uninitialized directory without credentials or state.
# A sentinel records attempts to run Terraform. Only the harness can use it.
migrate_fixture() (
    unset TF_CLI_CONFIG_FILE
    export PATH="$root/internal/migration/cli/testdata/acl:$PATH" HOME="$work/home"
    [[ "$(command -v terraform)" == "$root/internal/migration/cli/testdata/acl/terraform" ]]
    export ACL_TEST_LOG="$work/calls"
    "$work/migrator" analyze .
    "$work/migrator" migrate --dry-run .
    "$work/migrator" migrate --write . <<<forget
    [[ ! -e "$ACL_TEST_LOG" ]]
    cmp .terraform.lock.hcl "$fixture/before/.terraform.lock.hcl"
)
cp -R "$fixture/before/." "$work/project"
cd "$work/project"
migrate_fixture
for file in "$fixture"/after/*.tf; do cmp "$file" "${file##*/}"; done
rm -- .terraform.lock.hcl
terraform validate

cd "$work/unmanaged"
cp "$unmanaged/before.tf" main.tf
cp "$fixture/before/.terraform.lock.hcl" .terraform.lock.hcl
migrate_fixture
cmp main.tf "$unmanaged/after.tf"
cmp migration.tf "$unmanaged/migration.tf"
rm -- .terraform.lock.hcl
terraform validate

# Prove the forget and move with a real provider and synthetic local v0 state.
"$work/mock" >requests.log &
server_pid=$!
for _ in {1..100}; do
    [[ -s endpoint ]] && break
    sleep 0.05
done
endpoint=$(cat endpoint)
[[ "$endpoint" =~ ^https://127[.]0[.]0[.]1:[0-9]+$ ]]
export SSL_CERT_FILE="$PWD/cert.pem" FASTLY_API_URL="$endpoint" FASTLY_API_TOKEN=offline-only
cat > provider.tf <<HCL
provider "fastly" {
  api_endpoint = "$endpoint"
  api_token    = "offline-only"
}
HCL
write_legacy_state() {
    jq -n --argjson managed "$1" '
        def instance($type; $name; $attrs; $deps): {
          mode:"managed", type:$type, name:$name,
          provider:"provider[\"registry.terraform.io/fastly/fastly\"]",
          instances:[{schema_version:0,attributes:$attrs,sensitive_attributes:[],dependencies:$deps}]
        };
        {version:4,terraform_version:"1.9.8",serial:1,
         lineage:"84518844-945c-49af-9ade-a245aa4fa010",outputs:{},
         resources:[
           instance("fastly_compute_acl";"example";{id:"abc123",name:"example"};[]),
           instance("fastly_compute_acl_entries";"members";{
             id:"abc123/entries",compute_acl_id:"abc123",manage_entries:$managed,
             entries:(if $managed then {"192.0.2.0/24":"BLOCK","2001:db8::/64":"ALLOW"} else {} end)
           };["fastly_compute_acl.example"])
         ]}'
}
expect_blocked_plan() {
    local message=$1
    shift
    if terraform plan -input=false -no-color "$@" >invalid.log 2>&1; then
        echo "Expected Terraform to reject the plan with $message" >&2
        exit 1
    fi
    grep -Fq "$message" invalid.log || { cat invalid.log >&2; exit 1; }
}
write_legacy_state false >legacy.json

# Terraform can skip Read for a forget. A managed v0 collection must still fail.
jq '(.resources[] | select(.type=="fastly_compute_acl_entries").instances[0].attributes.manage_entries) = true' \
    legacy.json > terraform.tfstate
expect_blocked_plan 'Cannot forget Compute ACL entries'
jq '.resources[1].instances[0].attributes.entries={"192.0.2.0/24":"BLOCK"}' legacy.json > terraform.tfstate
expect_blocked_plan 'Cannot forget Compute ACL entries'

cp legacy.json terraform.tfstate
# shellcheck source=unmanaged.sh
source "$root/scripts/test-migration-compute-acl-entries/unmanaged.sh"
parent=fastly_acl.example
id=abc123
name=example
terraform plan -input=false -out=target.plan
terraform show -json target.plan >target.json
assert_unmanaged_plan target.json
terraform apply -input=false target.plan
terraform plan -input=false -detailed-exitcode
terraform show -json | jq -e --arg id "$id" --arg p "$parent" '
    .values.root_module.resources | length==1 and (.[0] | .address==$p and .values.id==$id)' >/dev/null
awk '$0 != "GET /resources/acls/abc123" {bad=1} END {exit !(NR && !bad)}' requests.log
echo "Verified one ACL move and one unmanaged forget with only local GET requests"

# Managed moves must fail on a false source mode, drift or a planned edit.
cd "$work/project"
cp "$work/unmanaged/provider.tf" .
cp "$work/unmanaged/legacy.json" terraform.tfstate
expect_blocked_plan 'Cannot migrate fastly_compute_acl_entries'
write_legacy_state true > legacy.json
jq '.resources[1].instances[0].attributes.entries["192.0.2.0/24"]="ALLOW"' legacy.json >terraform.tfstate
expect_blocked_plan 'Compute ACL changed during migration'
cp legacy.json terraform.tfstate
sed 's/"BLOCK"/"ALLOW"/' "$fixture/after/main.tf" >main.tf
expect_blocked_plan 'Unsafe Compute ACL migration'
expect_blocked_plan 'Unsafe Compute ACL migration' -refresh=false
sed 's/name = "example"/name = "renamed"/' "$fixture/after/main.tf" >main.tf
expect_blocked_plan 'Unsafe Compute ACL migration'
cp "$fixture/after/main.tf" main.tf
terraform plan -input=false -out=target.plan
terraform show -json target.plan | jq -e '
    (.resource_changes|length)==2 and (.resource_drift|length)==0 and
    all(.resource_changes[]; .change.actions==["no-op"] and .change.importing==null) and
    (INDEX(.resource_changes[]; .address) |
      (.["fastly_acl.example"] | .previous_address=="fastly_compute_acl.example" and .change.after.id=="abc123") and
      (.["fastly_acl_entries.members"] | .previous_address=="fastly_compute_acl_entries.members" and
        .change.after.acl_id=="abc123" and .change.after.entries=={"192.0.2.0/24":"BLOCK","2001:db8::/64":"ALLOW"}))' >/dev/null
terraform apply -input=false target.plan
terraform plan -input=false -detailed-exitcode
# The guard must not prevent future intentional edits. Never apply this update.
sed 's/"BLOCK"/"ALLOW"/' "$fixture/after/main.tf" >main.tf
terraform plan -input=false -out=edit.plan
terraform show -json edit.plan | jq -e '
    any(.resource_changes[]; .address=="fastly_acl_entries.members" and .change.actions==["update"])' >/dev/null
awk '$0 == "GET /resources/acls/abc123/entries" {entries=1; next}
     $0 != "GET /resources/acls/abc123" {bad=1}
     END {exit !(entries && !bad)}' "$work/unmanaged/requests.log"
echo "Verified managed moves, migration guards and ordinary edits with only local GET requests"
