#!/usr/bin/env bash
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
fixture="$root/internal/migration/migrate/testdata/snippets"
mkdir -p "$work/provider" "$work/project"
(cd "$root" && go build -o "$work/provider/terraform-provider-fastly" . &&
    go build -o "$work/migrator" ./cmd/fastly-tf-migrate)
cat > "$work/dev.tfrc" <<TFRC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$work/provider"
  }
  direct {}
}
TFRC
export TF_CLI_CONFIG_FILE="$work/dev.tfrc"
unset TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_validate
cd "$work/project"
cat > "$work/source.lock" <<'HCL'
provider "registry.terraform.io/fastly/fastly" {
  version = "10.3.0"
}
HCL
cp "$work/source.lock" .terraform.lock.hcl
cp -R "$fixture/vcl" .
cp "$fixture"/legacy/*.tf .
"$work/migrator" migrate --write --backup-dir "$work/backups" .
for f in "$fixture"/expected/*.tf; do cmp "$f" "${f##*/}"; done
diff -r "$fixture/vcl" vcl
cmp "$work/source.lock" .terraform.lock.hcl
rm -- .terraform.lock.hcl
terraform validate
