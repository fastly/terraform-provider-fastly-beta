def resource($address): .resource_changes[] | select(.address == $address);
(.resource_changes | length) == 2 and
all(.resource_changes[]; .change.importing == null) and
all(.output_changes[]?; .actions == ["no-op"]) and
(resource("fastly_service_cdn_auto.demo") |
 .previous_address == "fastly_service_vcl.demo" and .change.actions == ["no-op"] and
 .change.after.id == $service and any(.change.after.dictionary[]; .name == "a_config" and .dictionary_id == $dict)) and
(resource("fastly_service_dictionary_items.members") |
 .previous_address == null and .change.before.id == ($service + "/" + $dict) and
 if $mode == "true" then
   .change.actions == ["no-op"] and (.change.after | .service_id == $service and .dictionary_id == $dict and
      .id == ($service + "/" + $dict) and .items == $items and .legacy_manage_items == null)
 else .change.actions == ["forget"] and .change.before.legacy_manage_items == false and .change.before.service_id == $service and .change.before.dictionary_id == $dict
 end)
