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
# The mock returns compressed IPv6. Keep the legacy spelling in HCL and state.
members='[{"id":"E1","ip":"192.0.2.0","subnet":"24","negated":true,"comment":"migration-test"},{"id":"E2","ip":"2001:DB8:0::","subnet":"64","negated":false,"comment":""}]'
expected=$(jq -c 'map(.subnet |= tonumber | if .comment=="" then .comment=null else . end)' <<<"$members")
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
    sed -e 's/2001:db8::/2001:DB8:0::/' -e "s/manage_entries = true/manage_entries = $mode/; /manage_entries = omitted/d" "$fixtures/cdn_acl_entries/managed.tf" >entries.tf
    migrate_offline analyze .
    migrate_offline migrate --dry-run .
    migrate_offline migrate --write . <<<forget
    rm -- .terraform.lock.hcl
    terraform validate
    jq --argjson mode "$([[ $mode == true ]] && echo true || echo false)" --argjson members "$members" '
        .resources += [{mode:"managed",type:"fastly_service_acl_entries",name:"members",provider:.resources[0].provider,
            instances:[{schema_version:0,attributes:{id:"SID123/A2",service_id:"SID123",acl_id:"A2",
                manage_entries:$mode,entry:(if $mode then $members else [] end)}}]}]' "$data/legacy.tfstate.json" >original.json
    cp original.json terraform.tfstate
    if [[ "$mode" == true ]]; then
        reject_plan 'migration requires refresh|Unsafe CDN ACL migration' -refresh=false
        # Same content with another ID, unowned remote entry, and remote
        # comment drift must all abort the very first read.
        for mutation in '.entry[0].id="replaced"' '.entry=.entry[1:]' '.entry[1].comment="changed"'; do
            jq ".resources[-1].instances[0].attributes |= ($mutation)" original.json >terraform.tfstate
            reject_plan 'CDN ACL changed during migration'
            grep -Fq 'managed entry IDs' rejected.log
        done
        cp original.json terraform.tfstate
        cp entries.tf unchanged.hcl
        sed 's/migration-test/changed-in-config/' unchanged.hcl >entries.tf
        reject_plan 'Unsafe CDN ACL migration'
        mv -- unchanged.hcl entries.tf
    else
        for mutation in '.manage_entries=true' '.entry=[{"id":"E1","ip":"192.0.2.0","subnet":"24","negated":false,"comment":""}]' '.id="different/A2"'; do
            jq ".resources[-1].instances[0].attributes |= ($mutation)" original.json >terraform.tfstate
            reject_plan 'Cannot forget CDN ACL entries'
        done
    fi
    cp original.json terraform.tfstate
    plan migration
    jq -e --arg mode "$mode" --arg service SID123 --arg acl A2 --argjson entries "$expected" \
        -f "$root/scripts/test-migration-cdn-acl-entries/check-plan.jq" migration.json >/dev/null
    apply migration
    terraform plan -input=false -detailed-exitcode
    terraform show -json | jq -e --arg mode "$mode" --argjson entries "$expected" '
        INDEX(.values.root_module.resources[]; .address) |
        .["fastly_service_cdn_auto.demo"].values.id=="SID123" and
        (if $mode=="true" then length==2 and
            (.["fastly_service_cdn_acl_entries.members"].values |
                .id=="SID123/A2" and (.entry|sort_by(.id))==($entries|sort_by(.id)))
         else length==1 end)' >/dev/null
    if [[ "$mode" == true ]]; then
        cp service.tf unchanged-service.hcl
        cp entries.tf unchanged-entries.hcl
        # Unrelated service updates must keep unchanged ACL IDs known so
        # downstream entries plan no-op instead of replacement. Never apply.
        awk '
            { print }
            /^[ \t]*domain [{][ \t]*$/ { in_domain = 1; next }
            in_domain && /^[ \t]*[}][ \t]*$/ { in_domain = 0 }
            in_domain && /^[ \t]*name[ \t]*=/ {
                print "    comment = \"updated\""
                in_domain = 0
                edited = 1
            }
            END { exit !edited }
        ' unchanged-service.hcl >service.tf
        plan domain_comment
        jq -e --arg acl A2 '
            (.resource_changes | length) == 2 and
            all(.output_changes[]?; .actions == ["no-op"]) and
            (INDEX(.resource_changes[]; .address) |
              (.["fastly_service_cdn_auto.demo"] |
                .change.actions == ["update"] and
                any(.change.after.domain[]; .name == "cdn-containers-migration.example.com" and .comment == "updated") and
                any(.change.after.acl[]; .name == "z_blocked" and .acl_id == $acl) and
                ((.change.after_unknown.acl // []) | type == "array" and all(.[]; .acl_id != true))) and
              (.["fastly_service_cdn_acl_entries.members"] |
                .change.actions == ["no-op"] and
                (.change.replace_paths // []) == [] and
                .change.before.acl_id == $acl and
                .change.after.acl_id == $acl and
                .change.after_unknown.acl_id != true))' domain_comment.json >/dev/null
        # Renaming the referenced ACL must leave its acl_id unknown and force
        # replacement on the downstream entries resource via RequiresReplace().
        sed 's/"z_blocked"/"z_blocked_renamed"/g' unchanged-service.hcl >service.tf
        sed 's/"z_blocked"/"z_blocked_renamed"/g' unchanged-entries.hcl >entries.tf
        grep -Fq '"z_blocked_renamed"' service.tf
        grep -Fq '"z_blocked_renamed"' entries.tf
        plan acl_rename
        jq -e --arg acl A2 '
            (.resource_changes | length) == 2 and
            (INDEX(.resource_changes[]; .address) |
              (.["fastly_service_cdn_auto.demo"] |
                .change.actions == ["update"] and
                ((.change.after.acl | map(.name) | index("z_blocked_renamed")) as $renamed |
                  $renamed != null and
                  .change.after.acl[$renamed].acl_id == null and
                  .change.after_unknown.acl[$renamed].acl_id == true) and
                ((.change.after.acl | map(.name) | index("a_trusted")) as $kept |
                  $kept != null and
                  .change.after.acl[$kept].acl_id == "A1" and
                  .change.after_unknown.acl[$kept].acl_id != true)) and
              (.["fastly_service_cdn_acl_entries.members"] |
                (.change.actions | sort) == ["create", "delete"] and
                .change.before.acl_id == $acl and
                .change.after.acl_id == null and
                .change.after_unknown.acl_id == true and
                any(.change.replace_paths[]?; . == ["acl_id"])))' acl_rename.json >/dev/null
        mv -- unchanged-service.hcl service.tf
        mv -- unchanged-entries.hcl entries.tf
    fi
done
grep -Fxq 'GET /service/SID123/acl/A2/entries' "$work/requests.log"
awk '$1!="GET" {exit 1}' "$work/requests.log"
[[ ! -e "$work/terraform-invoked" ]]
echo '[INFO] Verified all three CDN ACL ownership modes, preserved ACL and entry IDs across updates, replacement on ACL rename, and zero writes to the local API.'
