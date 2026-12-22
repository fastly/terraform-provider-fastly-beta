resource "fastly_service_vcl" "demo" {
  name               = "cdn-settings-migration"
  comment            = "Settings move into one block."
  activate           = true
  stage              = false
  version_comment    = ""
  default_host       = "www.example.com"
  default_ttl        = 3600
  http3              = true
  stale_if_error     = true
  stale_if_error_ttl = 43200

  domain {
    name = "cdn-settings-migration.example.com"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }

  image_optimizer_default_settings {
    name          = "io_defaults"
    resize_filter = "lanczos3"
    webp          = true
  }
}

output "default_host" {
  value = fastly_service_vcl.demo.default_host
}

output "cache_policy" {
  value = {
    ttl       = fastly_service_vcl.demo.default_ttl
    http3     = fastly_service_vcl.demo.http3
    stale     = fastly_service_vcl.demo.stale_if_error
    stale_ttl = fastly_service_vcl.demo.stale_if_error_ttl
  }
}
