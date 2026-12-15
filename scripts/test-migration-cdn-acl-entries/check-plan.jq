def resource($address): .resource_changes[] | select(.address == $address);
(.resource_changes | length) == 2 and
all(.resource_changes[]; .change.importing == null) and
all(.output_changes[]?; .actions == ["no-op"]) and
(resource("fastly_service_cdn_auto.demo") |
 .previous_address == "fastly_service_vcl.demo" and .change.actions == ["no-op"] and
 .change.after.id == $service and any(.change.after.acl[]; .name == "z_blocked" and .acl_id == $acl)) and
(if $mode == "true" then
 resource("fastly_service_cdn_acl_entries.members") |
 .previous_address == "fastly_service_acl_entries.members" and .change.actions == ["no-op"] and
 (.change.after | .id == ($service + "/" + $acl) and .service_id == $service and .acl_id == $acl and
  (.entry | sort_by(.id)) == ($entries | sort_by(.id)))
else
 resource("fastly_service_acl_entries.members") |
 .previous_address == null and .change.actions == ["forget"] and
 .change.before.service_id == $service and .change.before.acl_id == $acl
end)
