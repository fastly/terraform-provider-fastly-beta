resource "terraform_data" "backends" {
  input = [
    { name = "origin-1", address = "origin-1.example.com" },
    { name = "origin-2", address = "origin-2.example.com" },
  ]
}

resource "fastly_service_cdn_auto" "test" {
  name          = "{{.SERVICE_NAME}}"
  force_destroy = true

  domain {
    name = "{{.DOMAIN_NAME}}"
  }

  dynamic "backend" {
    for_each = terraform_data.backends.output

    content {
      name    = backend.value.name
      address = backend.value.address
      port    = 80
    }
  }
}
