resource "fastly_service_vcl" "manual" {
  name     = "manual"
  activate = false
}

resource "fastly_service_compute" "staged" {
  name  = "staged"
  stage = true
}

resource "fastly_service_vcl" "conditional" {
  name     = "conditional"
  activate = var.promote
}

resource "fastly_service_vcl" "unsupported" {
  name = "unsupported"
  logging_logentries {}
}

resource "fastly_ngwaf_account_list" "ambiguous" {
  type = var.list_type
}

resource "fastly_user" "legacy" {}

resource "fastly_service_vcl" "products" {
  product_enablement { domain_inspector = true }
}

import {
  to = fastly_service_product_domain_inspector.products
  id = "must-never-appear-in-the-diagnostic"
}
