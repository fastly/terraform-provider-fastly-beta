#!/usr/bin/env bash
# Validates migrated traffic-block test configurations against the target provider schema.
# The dedicated CDN container scenario also tests a state move against a loopback mock.
set -euo pipefail
umask 077
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
fixture_set="${1-traffic}"
if (( $# > 1 )) || [[ "$fixture_set" != traffic && "$fixture_set" != rate_limiter && "$fixture_set" != cdn_containers && "$fixture_set" != backend_iam ]]; then
    printf 'Usage: %s [traffic|rate_limiter|cdn_containers|backend_iam]\n' "${0##*/}" >&2
    exit 2
fi
FIXTURES="$REPO_ROOT/internal/migration/migrate/testdata/$fixture_set"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tf-migrate-traffic-config.XXXXXX")"
trap 'rm -rf -- "$WORK_DIR"' EXIT
unset TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_validate TF_LOG TF_LOG_PATH FASTLY_DEBUG_MODE
mkdir -p "$WORK_DIR/provider"
(
    cd "$REPO_ROOT"
    go build -o "$WORK_DIR/provider/terraform-provider-fastly" .
    go build -o "$WORK_DIR/migrator" ./cmd/fastly-tf-migrate
)
cat > "$WORK_DIR/override.tfrc" <<TFRC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$WORK_DIR/provider"
  }
  direct {}
}
TFRC
export TF_CLI_CONFIG_FILE="$WORK_DIR/override.tfrc"
cat > "$WORK_DIR/legacy.lock.hcl" <<'HCL'
provider "registry.terraform.io/fastly/fastly" {
  version = "10.3.0"
}
HCL
fixtures=("$FIXTURES"/*/)
if [[ "$fixture_set" == cdn_containers ]]; then
    fixtures=("$REPO_ROOT/internal/migration/migrate/testdata/traffic/cdn_containers/")
fi
for fixture in "${fixtures[@]}"; do
    name="$(basename "$fixture")"
    mkdir -p "$WORK_DIR/$name"
    cd "$WORK_DIR/$name"
    cp "$fixture/legacy.tf" main.tf
    cp "$WORK_DIR/legacy.lock.hcl" .terraform.lock.hcl
    "$WORK_DIR/migrator" migrate --write --backup-dir "$WORK_DIR/backup-$name" .
    cmp main.tf "$fixture/expected.tf"
    cmp .terraform.lock.hcl "$WORK_DIR/legacy.lock.hcl"
    rm -- .terraform.lock.hcl
    # The published S3 example also declares AWS resources; validate only the Fastly config.
    if grep -q 'resource "aws_' main.tf; then
        awk '/^resource "aws_/{skip=1} skip&&/^}/{skip=0;next} !skip' main.tf > main.tf.fastly && mv main.tf.fastly main.tf
    fi
    terraform validate
    echo "[INFO] $name: migrated configuration is valid"
    if [[ "$fixture_set" == cdn_containers ]]; then
        "$REPO_ROOT/scripts/test-migration-cdn-containers/verify.sh"
    fi
done
