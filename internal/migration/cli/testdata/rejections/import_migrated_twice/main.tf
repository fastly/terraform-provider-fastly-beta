resource "fastly_service_vcl" "demo" {
  name = "demo"
}

import {
  to = fastly_service_vcl.demo
  id = "SYNTHETICID"
}

import {
  to = fastly_service_vcl.demo
  id = "SYNTHETICID"
}
