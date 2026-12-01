#!/usr/bin/env bash
# Extend the live service snapshot with versioned VCL and versionless content.
set -euo pipefail
umask 077
snapshot="$1"
project="$2"
service="$(jq -er '.id' "$snapshot")"
version="$(jq -er '.active_version' "$snapshot")"
base="${FASTLY_API_URL:-https://api.fastly.com}/service/$service"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

get() {
    curl --fail --silent --show-error -H "Fastly-Key: $FASTLY_API_TOKEN" "$base/$1"
}

for name in library main; do
    get "version/$version/vcl/$name" | jq -eS --arg name "$name" \
        --rawfile expected "$project/vcl/$name.vcl" '
        select(.name == $name and (.content | sub("\n+\\z"; "")) == ($expected | sub("\n+\\z"; "")))
        | select((.main | tostring) as $m |
            if $name == "main" then ($m == "true" or $m == "1")
            else ($m == "false" or $m == "0") end)
        | {name, main, content}' > "$work/$name"
done

for name in static-header dynamic-header; do
    get "version/$version/snippet/$name" | jq -eS --arg name "$name" '
        select(.name == $name and .type == "recv" and (.id | type == "string" and length > 0))
        | select(if $name == "static-header"
            then (.priority | tonumber) == 90 and (.dynamic | tostring) == "0"
               and (.content | sub("\n+\\z"; "")) == "set req.http.X-Static = \"active\";"
            else (.priority | tonumber) == 110 and (.dynamic | tostring) == "1" end)
        | {id, name, type, priority, dynamic, content}' > "$work/$name"
done
id="$(jq -er '.id' "$work/dynamic-header")"
get "snippet/$id" | jq -eS --arg service "$service" --arg id "$id" \
    --rawfile expected "$project/vcl/dynamic.vcl" '
    select(.service_id == $service and .snippet_id == $id and .content == $expected)
    | {service_id, snippet_id, content}' > "$work/body"

(cd "$project" && terraform show -json) | jq -eS --arg id "$id" --arg service "$service" \
    --rawfile expected "$project/vcl/dynamic.vcl" '
    [.values.root_module.resources[]? | select(.address == "fastly_service_dynamic_snippet_content.header[\"dynamic-header\"]")
     | .values | select(.id == ($service + "/" + $id) and .snippet_id == $id
        and .service_id == $service and .content == $expected and .manage_snippets == true)]
    | select(length == 1) | .[0] | {id, snippet_id, service_id, content, manage_snippets}' > "$work/state"

jq -S --slurpfile main "$work/main" --slurpfile library "$work/library" \
    --slurpfile static "$work/static-header" --slurpfile dynamic "$work/dynamic-header" \
    --slurpfile body "$work/body" --slurpfile state "$work/state" \
    '. + {vcl: [$library[], $main[]], snippets: [$static[], $dynamic[]],
          versionless: $body[0], content_resource: $state[0]}' "$snapshot" > "$snapshot.tmp"
mv -- "$snapshot.tmp" "$snapshot"
