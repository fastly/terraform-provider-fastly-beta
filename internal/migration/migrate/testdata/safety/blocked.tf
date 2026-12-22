resource "fastly_service_vcl" "cdn" {
  activate        = false
  stage           = true
  version_comment = "preserve me"

  logging_logentries {}
  backend {
    name            = "origin"
    error_threshold = 2
    iam_external_id = "external"
    iam_product     = "storage"
    iam_region      = "region"
    iam_role        = "role"
    iam_vendor      = "vendor"
  }
}

resource "fastly_service_compute" "compute" {
  activate        = false
  stage           = true
  version_comment = "preserve me"

  image_optimizer_default_settings {}
  logging_logentries {}
  logging_ftp {}
  logging_sftp {}
  logging_datadog {}
  logging_loggly {}
  logging_grafanacloudlogs {}
  logging_scalyr {}
  logging_newrelic {}
  logging_newrelicotlp {}
  logging_heroku {}
  logging_honeycomb {}
  logging_logshuttle {}
  logging_fos {}
}

resource "fastly_configstore" "store" {
  name          = "store"
  force_destroy = true
}

resource "fastly_routing_config" "routing" {}
resource "fastly_service_authorization" "authorization" {}
resource "fastly_user" "user" {}
resource "fastly_integration" "integration" { config = var.settings }
resource "fastly_tls_private_key" "key" { key_pem = var.private_key }
resource "fastly_tsig_key" "tsig" { secret = var.tsig_secret }
resource "fastly_custom_dashboard" "dashboard" { name = "dashboard" }
