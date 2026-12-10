# Shared by the offline Terraform regression and the live acceptance test.
assert_unmanaged_plan() {
    jq -e --arg id "$id" --arg addr "$parent" --arg name "$name" '
            .errored != true and .complete != false and (.deferred_changes | length)==0 and
            (.resource_changes | length)==2 and (.resource_drift | length)==0 and
            all(.resource_changes[]; .change.importing==null) and
            (INDEX(.resource_changes[]; .address) |
              (.[$addr] | .previous_address=="fastly_compute_acl.example" and
                .change.actions==["no-op"] and .change.after=={id:$id,name:$name}) and
              (.["fastly_compute_acl_entries.members"] |
                .previous_address==null and .change.actions==["forget"] and
                .change.before.id==($id+"/entries") and .change.before.compute_acl_id==$id and
                .change.before.manage_entries==false and .change.before.entries=={}))' "$1" >/dev/null
}

# Sourced by live.sh inside the isolated SDKv2 workspace.
verify_unmanaged_migration() {
    local inventory="{\"$owned\":\"ALLOW\",\"$external\":\"BLOCK\"}"
    local rc=0 report
    cp acl.tf "$work/source.tf"
    cp versions.tf "$work/versions.tf"
    migrate_offline analyze . >"$work/analysis.log"
    migrate_offline migrate --dry-run . >"$work/preview.log"
    for report in analysis preview; do
        grep -Fq 'no longer populate it with the originally configured entries' "$work/$report.log"
        grep -Fq 'Forget fastly_compute_acl_entries.members' "$work/$report.log"
        grep -Fq 'fastly_compute_acl.example -> fastly_acl.example' "$work/$report.log"
    done
    migrate_offline migrate --write . </dev/null >"$work/blocked.log" 2>&1 || rc=$?
    [[ "$rc" == 3 && ! -e migration.tf ]]
    grep -Fxq '  fastly_compute_acl_entries.members' "$work/blocked.log"
    grep -Fxq 'Existing entries will remain unchanged in Fastly.' "$work/blocked.log"
    grep -Fxq "Type 'forget' to confirm:" "$work/blocked.log"
    cmp acl.tf "$work/source.tf"
    cmp versions.tf "$work/versions.tf"
    migrate_offline migrate --write . <<<forget
    [[ ! -e "$work/terraform-invoked" ]]
    grep -Fq '>= 20.0.0' versions.tf
    grep -Fq 'destroy = false' migration.tf
    cmp "$work/legacy.tfstate" terraform.tfstate
    wait_entries "$inventory"

    rm -- .terraform.lock.hcl
    unset FASTLY_API_KEY
    export TF_CLI_CONFIG_FILE="$work/target.rc"
    trace_start "$work/target-trace.log"
    terraform validate
    # Replan before applying to simulate an interrupted customer workflow.
    local attempt
    for attempt in target resumed; do
        plan "$attempt"
        assert_unmanaged_plan "$attempt.json"
    done
    apply resumed
    terraform plan -input=false -detailed-exitcode
    trace_end no
    wait_entries "$inventory"
    terraform show -json | jq -e --arg id "$id" --arg p "$parent" '
        .values.root_module.resources | length==1 and (.[0] | .address==$p and .values.id==$id)' >/dev/null

    # A later out-of-band change is invisible to the migrated parent.
    change_entry update "$external" ALLOW
    inventory="{\"$owned\":\"ALLOW\",\"$external\":\"ALLOW\"}"
    wait_entries "$inventory"
    trace_start "$work/ordinary-trace.log"
    plan ordinary
    jq -e --arg id "$id" '(.resource_changes|length)==1 and
        (.resource_changes[0].change | .actions==["no-op"] and .after.id==$id)' ordinary.json >/dev/null
    apply ordinary
    terraform plan -input=false -detailed-exitcode
    trace_end no
    wait_entries "$inventory"
    terraform plan -input=false -replace="$parent" -out=recreate.plan >>"$work/terraform.log"
    terraform show -json recreate.plan | jq -e --arg p "$parent" '
        (.resource_changes|length)==1 and (.resource_changes[0] |
        .address==$p and (.change.actions|sort)==["create","delete"])' >/dev/null
    echo "[INFO] Verified manage_entries=$mode, parent identity, preserved external changes and final no-op"
}
