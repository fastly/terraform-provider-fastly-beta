variable "counter_key" {
  type    = string
  default = "req.http.Fastly-Client-IP"
}

resource "fastly_service_cdn_auto" "demo" {
  name = "multiple-limiters"

  domain {
    name = "multiple-limiters.example.com"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
  }

  response_object {
    name    = "limited"
    status  = 429
    content = "Slow down"
  }

  rate_limiter {
    name                 = "audit"
    action               = "log_only"
    logger_type          = "https"
    client_key           = ["req.http.Fastly-Client-IP"]
    http_methods         = ["POST", "GET"]
    penalty_box_duration = 1
    rps_limit            = 10
    window_size          = 1
  }

  rate_limiter {
    name                 = "throttle"
    action               = "response_object"
    response_object_name = "limited"
    client_key           = split(",", replace(var.counter_key, " ", ""))
    http_methods         = ["GET"]
    penalty_box_duration = 20
    feature_revision     = 1
    rps_limit            = 50
    window_size          = 60
  }
}
