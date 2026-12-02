variable "methods" {
  type    = string
  default = "POST,PUT"
}

locals {
  body = "Too many requests"
}

resource "fastly_service_cdn_auto" "demo" {
  name          = "rate-limit-migration"
  force_destroy = true

  domain {
    name = "rate-limit-migration.example.com"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }

  dictionary {
    name = "limited_urls"
  }

  rate_limiter {
    name                 = "burst"
    action               = "response"
    client_key           = ["req.http.Fastly-Client-IP", "req.http.User-Agent"]
    http_methods         = split(",", replace(var.methods, " ", ""))
    uri_dictionary_name  = "limited_urls"
    penalty_box_duration = 30
    rps_limit            = 100
    window_size          = 10

    response = {
      # Preserve the source expression and the literal response status.
      content      = local.body
      content_type = "text/plain"
      status       = 429
    }
  }
}

output "limiter_ids" {
  value = { for r in fastly_service_cdn_auto.demo.rate_limiter : r.name => r.rate_limiter_id }
}
