resource "fastly_service_acl_entries" "members" {
  service_id = fastly_service_vcl.demo.id
  acl_id = { for a in fastly_service_vcl.demo.acl : a.name => a.acl_id }["z_blocked"]
  manage_entries = true

  entry {
    ip = "192.0.2.0"
    subnet = "24"
    comment = "migration-test"
    negated = true
  }
  entry {
    ip = "2001:db8::"
    comment = ""
    subnet = "64"
  }
}
