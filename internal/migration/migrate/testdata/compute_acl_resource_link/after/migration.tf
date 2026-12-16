terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

moved {
  from = fastly_compute_acl.example
  to   = fastly_acl.example
}

moved {
  from = fastly_service_compute.demo
  to   = fastly_service_compute_auto.demo
}
