#!/usr/bin/env bash
# Migrates data source fixtures with the CLI and validates the result against
# the locally built target provider. No init, state or API access is needed.
set -euo pipefail
umask 077
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/tf-migrate-data-sources.XXXXXX")"
trap 'rm -rf -- "$WORK_DIR"' EXIT
unset TF_DATA_DIR TF_WORKSPACE TF_CLI_ARGS TF_CLI_ARGS_validate TF_LOG TF_LOG_PATH FASTLY_DEBUG_MODE
# Terraform validation must not inherit real Fastly credentials or endpoint
# environment defaults from the developer's shell. This is a subprocess.
while IFS='=' read -r name _; do
    case "$name" in
        FASTLY_*) unset "$name" ;;
    esac
done < <(env)
mkdir -p "$WORK_DIR/provider" "$WORK_DIR/legacy" "$WORK_DIR/second" "$WORK_DIR/blocked"
(
    cd "$REPO_ROOT"
    go build -o "$WORK_DIR/provider/terraform-provider-fastly" .
    go build -o "$WORK_DIR/migrator" ./cmd/fastly-tf-migrate
)
cat > "$WORK_DIR/override.tfrc" <<RC
provider_installation {
  dev_overrides {
    "fastly/fastly" = "$WORK_DIR/provider"
  }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$WORK_DIR/override.tfrc"
FIXTURES="$REPO_ROOT/internal/migration/migrate/testdata/data_sources"
# Match the synthetic source-version lock used by the other migration fixtures.
cat > "$WORK_DIR/legacy.lock.hcl" <<'HCL'
provider "registry.terraform.io/fastly/fastly" {
  version = "10.3.0"
}
HCL

cd "$WORK_DIR/legacy"
cp "$FIXTURES"/legacy/*.tf .
cp "$WORK_DIR/legacy.lock.hcl" .terraform.lock.hcl
"$WORK_DIR/migrator" migrate --write --backup-dir "$WORK_DIR/backup" .
for file in "$FIXTURES"/expected/*.tf; do
    cmp "$file" "${file##*/}"
done
cmp .terraform.lock.hcl "$WORK_DIR/legacy.lock.hcl"

# A second migration must report nothing to do and leave every file as it is.
cp -R . "$WORK_DIR/second"
"$WORK_DIR/migrator" migrate --write --backup-dir "$WORK_DIR/backup-second" .
diff -r "$WORK_DIR/second" .

# The synthetic lock is not a valid target-provider selection.
rm -- .terraform.lock.hcl
terraform validate
echo "[INFO] data source migration output is target-valid and stable"

# A positional pops lookup cannot be preserved: every command must refuse and
# the project must stay byte-identical, including the otherwise safe rename.
cd "$WORK_DIR/blocked"
cp "$FIXTURES"/blocked/main.tf .
cp "$WORK_DIR/legacy.lock.hcl" .terraform.lock.hcl
cp -R . "$WORK_DIR/blocked-before"
for args in "analyze" "migrate --dry-run" "migrate --write --backup-dir $WORK_DIR/backup-blocked"; do
    set +e
    # shellcheck disable=SC2086
    output=$("$WORK_DIR/migrator" $args . 2>&1)
    status=$?
    set -e
    [[ $status -ne 0 ]] || { echo "[FAIL] '$args' accepted a positional pops lookup" >&2; exit 1; }
    grep -q "main.tf:10" <<<"$output" || { echo "[FAIL] '$args' did not report main.tf:10:" >&2; echo "$output" >&2; exit 1; }
done
diff -r "$WORK_DIR/blocked-before" .
[[ ! -e "$WORK_DIR/backup-blocked" ]] || { echo "[FAIL] blocked write created backups" >&2; exit 1; }
echo "[INFO] positional pops lookup blocks every command and writes nothing"
