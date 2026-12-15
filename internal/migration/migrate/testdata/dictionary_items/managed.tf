resource "fastly_service_dictionary_items" "members" {
  service_id = fastly_service_vcl.demo.id
  dictionary_id = { for d in fastly_service_vcl.demo.dictionary : d.name => d.dictionary_id }["a_config"]
  manage_items = true
  items = { bootstrap = "fixture-private-value", blank = "" }
}
