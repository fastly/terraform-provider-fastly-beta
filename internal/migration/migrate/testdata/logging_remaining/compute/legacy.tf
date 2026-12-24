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
  logging_datadog {
    name = "datadog"
    token = var.credential
    region = "EU1"
    processing_region = "us"
  }
  logging_ftp {
    name = "ftp"
    address = "ftp.example.invalid"
    user = "log-user"
    password = var.credential
    path = "logs/"
    port = 2121
    period = 600
    gzip_level = "6"
    message_type = "blank"
    timestamp_format = "%Y-%m-%d"
  }
  logging_sftp {
    name = "sftp"
    address = "example.com"
    user = "username"
    secret_key = var.credential
    path = "logs/"
    ssh_known_hosts = "example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEmuNYPrqg9tjqfR14ye3Pvsm9sjIx6EJwm5tMXIMaN1"
    compression_codec = "zstd"
  }
  logging_loggly {
    name = "loggly"
    token = var.credential
  }
  logging_grafanacloudlogs {
    name = "grafanacloudlogs"
    url = "https://logs.example.invalid/loki/api/v1/push"
    user = "12345"
    index = "{\"service\":\"test\"}"
    token = var.credential
  }
  logging_scalyr {
    name = "scalyr"
    token = var.credential
    region = "EU"
    project_id = "compute-logs"
  }
  logging_newrelic {
    name = "newrelic"
    token = var.credential
    region = "EU"
  }
  logging_heroku {
    name = "heroku"
    token = var.credential
    url = "https://1.us.logplex.io/logs"
  }
  logging_honeycomb {
    name = "honeycomb"
    dataset = "compute"
    token = var.credential
  }
  logging_logshuttle {
    name = "logshuttle"
    token = var.credential
    url = "https://logs.example.invalid/logshuttle"
  }
  logging_fos {
    name = "fos"
    bucket_name = "example-bucket"
    region = "us-east"
    path = "compute/"
    message_type = "blank"
  }
}
