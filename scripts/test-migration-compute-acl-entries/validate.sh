#!/usr/bin/env bash
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
fixture="$root/internal/migration/migrate/testdata/compute_acl_entries"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/provider" "$work/project"
(cd "$root" && go build -o "$work/provider/terraform-provider-fastly" . && go build -o "$work/migrator" ./cmd/fastly-tf-migrate)
cp -R "$fixture/before/." "$work/project"
cd "$work/project"
"$work/migrator" migrate --write --backup-dir "$work/backup" --legacy-plan "$fixture/legacy-plan.json" .
cmp .terraform.lock.hcl "$fixture/before/.terraform.lock.hcl"
for file in "$fixture"/after/*.tf; do cmp "$file" "${file##*/}"; done
rm -- .terraform.lock.hcl
cat > "$work/config.tfrc" <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$work/provider"
  }
  direct {}
}
RC
TF_CLI_CONFIG_FILE="$work/config.tfrc" terraform validate
