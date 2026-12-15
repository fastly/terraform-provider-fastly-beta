resource "fastly_service_dictionary_items" "members" {
  service_id = fastly_service_cdn_auto.demo.id
  dictionary_id = { for d in fastly_service_cdn_auto.demo.dictionary : d.name => d.dictionary_id }["a_config"]
  items = { bootstrap = "fixture-private-value", blank = "" }
}
