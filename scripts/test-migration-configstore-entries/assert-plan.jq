(.errored == false and .complete == true) and
(.resource_changes | length == 2) and (.resource_drift | length == 0) and
all(.resource_changes[]; .change.importing == null) and
(INDEX(.resource_changes[]; .address) |
 (.["fastly_configstore.store"] |
    .previous_address == null and .change.actions == ["no-op"] and
    .change.after == {id:$id,name:$name}) and
 (if $managed then
    .["fastly_configstore_items.example"] |
    .previous_address == "fastly_configstore_entries.example" and
    .change.actions == ["no-op"] and
    .change.after == {id:($id+"/items"),store_id:$id,items:$items}
  else
    .["fastly_configstore_entries.example"] |
    .previous_address == null and .change.actions == ["forget"] and
    .change.before.id == ($id+"/entries") and .change.before.store_id == $id
  end))
