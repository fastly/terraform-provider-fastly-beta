output "ids" {
  value = [
    fastly_service_cdn_acl_entries.members.id,
    fastly_service_cdn_acl_entries.members.service_id,
    fastly_service_cdn_acl_entries.members.acl_id,
  ]
}
