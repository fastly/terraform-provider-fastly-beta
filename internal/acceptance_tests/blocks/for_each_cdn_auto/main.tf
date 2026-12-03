resource "fastly_service_cdn_auto" "each" {
  for_each = var.domains

  name          = "${var.prefix}-${each.key}"
  force_destroy = true

  domain {
    name = each.value
  }

  backend {
    name    = "origin"
    address = "origin.example.com"
    port    = 80
  }
}

output "ids" {
  value = { for k, s in fastly_service_cdn_auto.each : k => s.id }
}
