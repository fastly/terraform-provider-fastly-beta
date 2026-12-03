resource "fastly_service_cdn_auto" "test" {
  name = "{{.SERVICE_NAME}}"
{{.EXTRA}}

  domain {
    name = "{{.DOMAIN_NAME}}"
  }

  backend {
    name    = "origin"
    address = "origin.example.com"
    port    = 80
  }
}
