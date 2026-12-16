variable "credential" { type = string }
variable "format" { type = string }

resource "fastly_service_compute" "demo" {
  name = "migration-remaining-logging"
  force_destroy = true

  domain {
    name = "migration.example.invalid"
  }
  backend {
    name = "origin"
    address = "origin.example.invalid"
  }

  logging_newrelicotlp {
    name = "newrelicotlp"
    token = var.credential
    url = "https://otlp.example.invalid"
    region = "EU"
    processing_region = "eu"
    format = var.format
    format_version = 2
    placement = "none"
    response_condition = ""
  }
}
