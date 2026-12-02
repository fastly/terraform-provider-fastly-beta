resource "fastly_service_dynamic_snippet_content" "header" {
  for_each = {
    for s in fastly_service_cdn_auto.demo.dynamic_snippet : s.name => s if s.name == "dynamic-header"
  }
  service_id = fastly_service_cdn_auto.demo.id
  snippet_id = each.value.snippet_id

  content         = file("${path.module}/vcl/dynamic.vcl")
  manage_snippets = true
}
