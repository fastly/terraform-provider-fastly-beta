resource "fastly_service_dictionary_items" "settings" {
  service_id = fastly_service_cdn_auto.demo.id
  dictionary_id = { for d in fastly_service_cdn_auto.demo.dictionary : d.name => d.dictionary_id }["b_settings"]
  items = { bootstrap = "private-test-settings", blank = "" }
}
