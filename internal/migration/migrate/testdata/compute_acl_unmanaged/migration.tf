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

removed {
  from = fastly_compute_acl_entries.members
  lifecycle {
    destroy = false
  }
}
