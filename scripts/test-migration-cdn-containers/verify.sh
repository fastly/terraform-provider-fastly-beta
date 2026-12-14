#!/usr/bin/env bash
# Called from the migrated golden fixture by test-migration-traffic/validate.sh.
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/../.." && pwd)"
data="$root/scripts/test-migration-cdn-containers/testdata"
: "${TF_CLI_CONFIG_FILE:?Run make test-migration-cdn-containers-config}"
work="$(mktemp -d "${TMPDIR:-/tmp}/tf-cdn-containers.XXXXXX")"
cleanup() {
    if [[ -n "${pid:-}" ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
unset TF_CLI_ARGS TF_CLI_ARGS_plan TF_CLI_ARGS_apply TF_CLI_ARGS_show TF_VAR_service_name FASTLY_API_KEY
cp main.tf migration.tf "$work/"
(cd "$root" && go build -o "$work/mock" "$data/mock.go")
cd "$work"
./mock >requests.log &
pid=$!
for _ in {1..100}; do
    [[ -s endpoint ]] && break
    sleep 0.05
done
endpoint="$(cat endpoint)"
[[ "$endpoint" =~ ^https://127[.]0[.]0[.]1:[0-9]+$ ]]
export FASTLY_API_URL="$endpoint" FASTLY_API_TOKEN=offline-only SSL_CERT_FILE="$PWD/cert.pem" CHECKPOINT_DISABLE=1

# Removing this force_destroy ACL would use the old ID and policy without Read.
jq '.resources[0].instances[0].attributes.acl[0].acl_id = "old-id"' "$data/legacy.tfstate.json" >terraform.tfstate
cat >override.tf <<'HCL'
resource "fastly_service_cdn_auto" "demo" {
  acl { name = "a_trusted" }
}
HCL
if terraform plan -refresh=false -input=false -no-color >skipped.log 2>&1; then
    echo "Migration accepted an ACL removal without verifying the moved container IDs" >&2
    exit 1
fi
grep -Fq 'CDN container migration requires refresh' skipped.log || { cat skipped.log >&2; exit 1; }
rm -- override.tf

# A same-name replacement must never inherit the original deletion policy.
for mismatch in 'acl[0].acl_id = "other"' 'dictionary[0].dictionary_id = "other"' \
    'dictionary[0].write_only = false' 'acl = .acl[1:]'; do
    jq ".resources[0].instances[0].attributes |= (.$mismatch)" "$data/legacy.tfstate.json" >terraform.tfstate
    if terraform plan -input=false -no-color >blocked.log 2>&1; then
        echo "Migration accepted incompatible legacy state ($mismatch)" >&2
        exit 1
    fi
    grep -Fq 'CDN containers changed during migration' blocked.log || { cat blocked.log >&2; exit 1; }
    grep -Fq 'pre-move' blocked.log || { cat blocked.log >&2; exit 1; }
done

# A 404 on the first refresh must require a recovery decision.
jq '.resources[0].instances[0].attributes.id = "missing-service"' "$data/legacy.tfstate.json" >terraform.tfstate
if terraform plan -input=false -no-color >missing.log 2>&1; then
    echo "Migration accepted a missing service" >&2
    exit 1
fi
grep -Fq 'Fastly service not found during CDN container migration' missing.log || { cat missing.log >&2; exit 1; }

cp "$data/legacy.tfstate.json" terraform.tfstate
terraform plan -input=false -out=move.tfplan
terraform show -json move.tfplan | jq -e '
    (.resource_changes | length) == 1 and
    (.resource_changes[0] |
        .address == "fastly_service_cdn_auto.demo" and .previous_address == "fastly_service_vcl.demo" and
        .change.importing == null and .change.actions == ["no-op"]) and
    all(.output_changes[]; .actions == ["no-op"])' >/dev/null
terraform apply -input=false move.tfplan
terraform plan -input=false -detailed-exitcode
terraform show -json | jq -e --slurpfile legacy "$data/legacy.tfstate.json" '
    $legacy[0].resources[0].instances[0].attributes as $old |
    (.values.root_module.resources | length) == 1 and
    (.values.root_module.resources[0] | .address == "fastly_service_cdn_auto.demo" and
        (.values | .id == $old.id and .active_version == $old.active_version and
            .acl == ($old.acl | sort_by(.name)) and .dictionary == ($old.dictionary | sort_by(.name)))) and
    .values.outputs == $legacy[0].outputs' >/dev/null
# Once the move is complete, ordinary refresh must surface drift normally.
# Alter only this disposable target state, leaving the mock unchanged.
jq '.resources[0].instances[0].attributes.acl[0].acl_id = "stale"' terraform.tfstate >stale.json
mv -- stale.json terraform.tfstate
terraform plan -input=false -refresh-only -out=refresh.tfplan
terraform show -json refresh.tfplan | jq -e '
    any(.resource_drift[]?; .address == "fastly_service_cdn_auto.demo" and
        .change.before.acl[0].acl_id == "stale" and .change.after.acl[0].acl_id == "A1")' >/dev/null
# An ordinary 404 after verification still reports external deletion.
jq '.resources[0].instances[0].attributes.id = "missing-service"' terraform.tfstate >missing.json
mv -- missing.json terraform.tfstate
terraform plan -refresh-only -input=false -out=missing.tfplan
terraform show -json missing.tfplan | jq -e '
    any(.resource_drift[]?; .address == "fastly_service_cdn_auto.demo" and .change.actions == ["delete"])' >/dev/null
for kind in acl dictionary; do
    grep -Fxq "GET /service/SID123/version/7/$kind" requests.log
done
awk '$1 != "GET" {exit 1}' requests.log
echo "[INFO] Verified CDN container IDs, settings, outputs, drift rejection and a read-only move"
