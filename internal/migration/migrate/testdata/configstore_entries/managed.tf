resource "fastly_configstore" "store" {
  name = "migration_store"
}

resource "fastly_configstore_entries" "example" {
  store_id = fastly_configstore.store.id
  manage_entries = true
  entries = {
    greeting = "fixture-private-value"
    blank = ""
  }
}
