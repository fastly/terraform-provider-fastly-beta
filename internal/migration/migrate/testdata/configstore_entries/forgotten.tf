terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

removed {
  from = fastly_configstore_entries.example
  lifecycle {
    destroy = false
  }
}
