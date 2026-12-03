resource "fastly_service_cdn_auto" "www" {
  name          = var.name
  force_destroy = true

  domain {
    name = var.domain
  }

  backend {
    name    = "origin"
    address = "origin.example.com"
    port    = 80
  }
}

output "id" {
  value = fastly_service_cdn_auto.www.id
}

output "active_version" {
  value = fastly_service_cdn_auto.www.active_version
}
