resource "fastly_service_cdn_auto" "service" {
  name          = var.name
  force_destroy = true

  domain {
    name = "${var.subdomain}.fastly-example.com"
  }

  dynamic "backend" {
    for_each = var.backends

    content {
      name    = backend.value.name
      address = backend.value.address
      port    = 80
    }
  }
}

output "id" {
  value = fastly_service_cdn_auto.service.id
}
