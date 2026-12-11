#!/usr/bin/env bash
# The VCL harness has checked the test service name, ID and active version.
# Seed versionless members only during setup, outside the migration trace.
set -euo pipefail
umask 077
destination="$1"
phase="$2"
id="$(jq -er '.id | select(test("^[A-Za-z0-9]+$"))' "$destination")"
version="$(jq -er '.active_version' "$destination")"
base="${FASTLY_API_URL:-https://api.fastly.com}/service/$id"
api() {
    curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" "$@"
}

# Check both the service state and the two name-keyed outputs independently
# against the API. Never read items from the write-only dictionary.
api "$base/version/$version/acl" >"$destination.acls"
api "$base/version/$version/dictionary" >"$destination.dictionaries"
terraform show -json | jq -eS --slurpfile service "$destination" \
    --slurpfile acls "$destination.acls" --slurpfile dicts "$destination.dictionaries" '
    def boolean:
        if . == true or . == 1 or . == "1" or . == "true" then true
        elif . == false or . == 0 or . == "0" or . == "false" then false
        else error("invalid write_only") end;
    .values as $state | $state.root_module.resources[0].values as $s |
    ($s.acl | sort_by(.name)) as $acl |
    ($s.dictionary | sort_by(.name)) as $dictionary |
    select(($state.root_module.resources | length) == 1 and $s.id == $service[0].id and
        $s.active_version == $service[0].active_version and
        ($acl | map([.name, .force_destroy])) == [["a_trusted",false],["z_blocked",true]] and
        ($dictionary | map([.name, .force_destroy, .write_only])) ==
            [["a_config",false,false],["z_private",true,true]] and
        ($acl | map([.name,.acl_id])) == ($acls[0] | sort_by(.name) | map([.name,.id])) and
        ($dictionary | map([.name,.dictionary_id,.write_only])) ==
            ($dicts[0] | sort_by(.name) | map([.name,.id,(.write_only | boolean)])) and
        $state.outputs.acl_ids.value == ($acl | map({key:.name,value:.acl_id}) | from_entries) and
        $state.outputs.dictionary_ids.value == ($dictionary | map({key:.name,value:.dictionary_id}) | from_entries)) |
    $service[0] + {acl:$acl,dictionary:$dictionary}
' >"$destination.containers" || { echo "Nested state, settings or output IDs do not match Fastly" >&2; exit 1; }

acl="$(jq -er '.acl[] | select(.name=="z_blocked").acl_id | select(test("^[A-Za-z0-9]+$"))' "$destination.containers")"
dict="$(jq -er '.dictionary[] | select(.name=="a_config").dictionary_id | select(test("^[A-Za-z0-9]+$"))' "$destination.containers")"
if [[ "$phase" == seed ]]; then
    api --data-urlencode ip=192.0.2.0 --data-urlencode subnet=24 --data-urlencode comment=migration-test \
        "$base/acl/$acl/entry" >/dev/null
    api --data-urlencode item_key=outside --data-urlencode item_value=preserve \
        "$base/dictionary/$dict/item" >/dev/null
    terraform plan -input=false -detailed-exitcode
fi

for _ in {1..15}; do
    api "$base/acl/$acl/entries" >"$destination.entries"
    api "$base/dictionary/$dict/items" >"$destination.items"
    if jq -eS --slurpfile entries "$destination.entries" --slurpfile items "$destination.items" '
        select(($entries[0] | length) == 1 and ($items[0] | length) == 1) |
        $entries[0][0] as $entry | $items[0][0] as $item |
        select(($entry.id | length) > 0 and $entry.ip == "192.0.2.0" and
            ($entry.subnet | tonumber) == 24 and $entry.comment == "migration-test" and
            $item.item_key == "outside" and $item.item_value == "preserve") |
        . + {entry: ($entry | {id, ip, subnet, negated, comment}), item: ($item | {item_key, item_value})}
    ' "$destination.containers" >"$destination.tmp"; then
        mv -- "$destination.tmp" "$destination"
        echo "[INFO] Verified ACL and dictionary identities, settings and external members ($phase)"
        exit 0
    fi
    sleep 2
done
echo "Expected external ACL entry and dictionary item missing or changed" >&2
exit 1
