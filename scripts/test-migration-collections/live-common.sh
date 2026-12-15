# Sourced by the versionless collection acceptance tests.
versions() {
    cat >versions.tf <<HCL
terraform {
  required_version = ">= 1.9.0"
  required_providers {
    fastly = { source = "fastly/fastly", version = "$1" }
  }
}
HCL
}
plan() {
    terraform plan -input=false -out="$1.plan" >>"$work/terraform.log"
    terraform show -json "$1.plan" > "$1.json"
    jq -e '.errored != true and .complete != false and (.deferred_changes | length == 0)' "$1.json" >/dev/null
}
apply() { terraform apply -input=false "$1.plan" >>"$work/terraform.log"; }
# Run the actual CLI without credentials or a usable Terraform executable.
migrate_offline() (
    unset FASTLY_API_TOKEN FASTLY_API_KEY TF_CLI_CONFIG_FILE
    export PATH="$root/internal/migration/cli/testdata/acl" ACL_TEST_LOG="$work/terraform-invoked"
    "$work/migrate" "$@"
)
trace_start() { export FASTLY_DEBUG_MODE=true TF_LOG=TRACE TF_LOG_PATH="$1"; }
check_read_trace() {
    local trace="$TF_LOG_PATH"
    unset FASTLY_DEBUG_MODE TF_LOG TF_LOG_PATH
    awk -v path="$1" -v suffix="$2" -v require_entries="$3" '
          /Fastly --> / {line=$0; sub(/^.*Fastly --> /,"",line)}
          /http\.Request \(dump\): / {line=$0; sub(/^.*http\.Request \(dump\): [^A-Z]*/,"",line)}
          !length(line) {next}
          { $0=line; line=""; sub(/^https:\/\/api\.fastly\.com/,"",$2); sub(/[":]+$/,"",$2) }
          $1 !~ /^(GET|HEAD)$/ {unsafe=1}
          $1=="GET" && $2==path {parent=1}
          $1=="GET" && ($2==path suffix || index($2,path suffix "?")==1) {entries=1}
          END {exit !(parent && (require_entries == "no" || entries) && !unsafe)}' "$trace"
}
