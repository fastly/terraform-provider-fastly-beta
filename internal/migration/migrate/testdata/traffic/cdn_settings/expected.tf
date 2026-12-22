resource "fastly_service_cdn_auto" "demo" {
  name               = "cdn-settings-migration"
  comment            = "Settings move into one block."

  domain {
    name = "cdn-settings-migration.example.com"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }

  image_optimizer_default_settings {
    resize_filter = "lanczos3"
    webp          = true
  }
  settings {
    default_host       = "www.example.com"
    default_ttl        = 3600
    http3              = true
    stale_if_error     = true
    stale_if_error_ttl = 43200
  }
}

output "default_host" {
  value = fastly_service_cdn_auto.demo.settings[0].default_host
}

output "cache_policy" {
  value = {
    ttl       = fastly_service_cdn_auto.demo.settings[0].default_ttl
    http3     = fastly_service_cdn_auto.demo.settings[0].http3
    stale     = fastly_service_cdn_auto.demo.settings[0].stale_if_error
    stale_ttl = fastly_service_cdn_auto.demo.settings[0].stale_if_error_ttl
  }
}
