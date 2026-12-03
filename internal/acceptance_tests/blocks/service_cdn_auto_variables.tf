variable "name" {
  type = string
}

variable "domains" {
  type = list(string)
}

variable "backends" {
  type = list(object({
    name    = string
    address = string
  }))
}

resource "fastly_service_cdn_auto" "test" {
  name          = var.name
  force_destroy = true

  dynamic "domain" {
    for_each = var.domains

    content {
      name = domain.value
    }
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
