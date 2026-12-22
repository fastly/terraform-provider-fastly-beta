resource "fastly_service_vcl" "demo" {
  name = "demo"
}

import {
  to = fastly_service_vcl.demo[var.key]
  id = "SYNTHETICID"
}
