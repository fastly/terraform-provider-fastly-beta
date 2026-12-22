terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

moved {
  from = fastly_service_vcl.demo
  to   = fastly_service_cdn_auto.demo
}

removed {
  from = fastly_service_acl_entries.members
  lifecycle {
    destroy = false
  }
}
