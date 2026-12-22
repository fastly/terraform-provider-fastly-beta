variable "service_name" {
  type    = string
  default = "compute-blocks-migration"
}

resource "fastly_service_compute" "demo" {
  name            = var.service_name
  activate        = true
  stage           = false
  version_comment = ""

  domain {
    name = "${var.service_name}.example.com"
  }

  backend {
    name        = "origin"
    address     = "www.example.com"
    port        = 443
    healthcheck = "origin_check"
  }

  healthcheck {
    name              = "origin_check"
    host              = "www.example.com"
    path              = "/healthz"
    method            = "GET"
    http_version      = "1.1"
    expected_response = 200
    check_interval    = 10000
    timeout           = 2000
    window            = 5
    threshold         = 3
    initial           = 2
    headers           = ["X-Check: synthetic"]
  }

  # Write-only dictionaries keep their deletion guard.
  dictionary {
    name          = "z_private"
    write_only    = true
    force_destroy = true
  }

  dictionary {
    name = "a_config"
  }

  logging_papertrail {
    name              = "papertrail"
    address           = "logs.example.com"
    port              = 514
    processing_region = "us"
  }

  package {
    filename = "package.tar.gz"
  }
}

output "dictionary_ids" {
  value = { for d in fastly_service_compute.demo.dictionary : d.name => d.dictionary_id }
}
