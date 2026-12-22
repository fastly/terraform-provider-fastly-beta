resource "fastly_acl" "example" {
  name = "example"
}

resource "fastly_acl_entries" "members" {
  acl_id = fastly_acl.example.id
  entries = {
    "192.0.2.0/24" = "BLOCK"
    "2001:db8::/64" = "ALLOW"
  }
}
