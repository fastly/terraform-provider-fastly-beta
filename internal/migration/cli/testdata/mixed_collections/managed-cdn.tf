resource "fastly_service_cdn_acl_entries" "trusted" {
  service_id = fastly_service_cdn_auto.demo.id
  acl_id = { for a in fastly_service_cdn_auto.demo.acl : a.name => a.acl_id }["a_trusted"]

  entry {
    ip = "192.0.2.0"
    subnet = 24
    comment = "migration-test"
    negated = true
  }
  entry {
    ip = "2001:db8::"
    comment = null
    subnet = 64
  }
}
