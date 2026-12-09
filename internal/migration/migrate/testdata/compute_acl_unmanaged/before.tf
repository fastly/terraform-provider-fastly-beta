resource "fastly_compute_acl" "example" {
  name = "example"
}

resource "fastly_compute_acl_entries" "members" {
  compute_acl_id = fastly_compute_acl.example.id
  manage_entries = false
  entries = {
    "192.0.2.0/24" = "BLOCK"
    "2001:db8::/64" = "ALLOW"
  }
}
