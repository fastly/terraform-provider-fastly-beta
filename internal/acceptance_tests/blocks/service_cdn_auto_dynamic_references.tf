variable "name" {
  type = string
}

variable "domain" {
  type = string
}

variable "backends" {
  type = list(object({
    name    = string
    address = string
  }))
}

variable "condition_names" {
  type = list(string)
}

variable "healthcheck_names" {
  type = list(string)
}

resource "fastly_service_cdn_auto" "test" {
  name          = var.name
  force_destroy = true

  domain {
    name = var.domain
  }

  dynamic "condition" {
    for_each = var.condition_names

    content {
      name      = condition.value
      type      = "REQUEST"
      statement = "req.url ~ \"^/${condition.value}\""
    }
  }

  dynamic "healthcheck" {
    for_each = var.healthcheck_names

    content {
      name = healthcheck.value
      host = "example.com"
      path = "/healthz"
    }
  }

  dynamic "backend" {
    for_each = var.backends

    content {
      name              = backend.value.name
      address           = backend.value.address
      port              = 80
      request_condition = "api"
      healthcheck       = "hc"
    }
  }

  director {
    name     = "pool"
    backends = [for b in var.backends : b.name]
  }

  header {
    name              = "strip-id"
    action            = "delete"
    type              = "request"
    destination       = "http.x-amz-request-id"
    request_condition = "api"
  }
}
