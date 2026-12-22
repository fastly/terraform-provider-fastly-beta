resource "fastly_configstore" "store" {
  name = "migration_store"
}

resource "fastly_configstore_items" "example" {
  store_id = fastly_configstore.store.id
  items = {
    greeting = "fixture-private-value"
    blank = ""
  }
}
