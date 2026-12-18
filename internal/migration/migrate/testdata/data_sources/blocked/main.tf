data "fastly_compute_acls" "all" {}

data "fastly_datacenters" "all" {}

output "acl_ids" {
  value = data.fastly_compute_acls.all.acls[*].id
}

output "first_pop" {
  value = data.fastly_datacenters.all.pops[0].code
}
