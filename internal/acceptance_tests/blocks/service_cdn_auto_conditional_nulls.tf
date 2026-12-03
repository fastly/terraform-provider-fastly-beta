variable "name" {
  type = string
}

variable "domain" {
  type = string
}

variable "enable_backend" {
  type    = bool
  default = true
}

variable "port" {
  type    = number
  default = null
}

variable "use_ssl" {
  type    = bool
  default = null
}

variable "ssl_hostname" {
  type    = string
  default = null
}

resource "fastly_service_cdn_auto" "test" {
  name          = var.name
  force_destroy = true

  domain {
    name = var.domain
  }

  dynamic "backend" {
    for_each = var.enable_backend ? [1] : []

    content {
      name              = "origin"
      address           = "origin.example.com"
      port              = var.port != null ? var.port : null
      use_ssl           = var.use_ssl
      ssl_cert_hostname = var.ssl_hostname != null ? var.ssl_hostname : null
      ssl_sni_hostname  = var.ssl_hostname != null ? var.ssl_hostname : null
    }
  }
}
