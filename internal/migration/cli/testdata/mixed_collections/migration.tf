terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

moved {
  from = fastly_compute_acl.first
  to   = fastly_acl.first
}

moved {
  from = fastly_compute_acl.example
  to   = fastly_acl.example
}

moved {
  from = fastly_compute_acl_entries.members
  to   = fastly_acl_entries.members
}

moved {
  from = fastly_service_acl_entries.trusted
  to   = fastly_service_cdn_acl_entries.trusted
}

moved {
  from = fastly_configstore_entries.example
  to   = fastly_configstore_items.example
}

moved {
  from = fastly_compute_acl.second
  to   = fastly_acl.second
}

moved {
  from = fastly_service_vcl.demo
  to   = fastly_service_cdn_auto.demo
}

removed {
  from = fastly_compute_acl_entries.first
  lifecycle {
    destroy = false
  }
}

removed {
  from = fastly_compute_acl_entries.second
  lifecycle {
    destroy = false
  }
}

removed {
  from = fastly_configstore_entries.first
  lifecycle {
    destroy = false
  }
}

removed {
  from = fastly_service_acl_entries.members
  lifecycle {
    destroy = false
  }
}

removed {
  from = fastly_service_dictionary_items.members
  lifecycle {
    destroy = false
  }
}
