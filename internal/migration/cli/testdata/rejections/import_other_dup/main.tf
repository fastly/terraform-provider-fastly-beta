resource "fastly_service_vcl" "demo" {
  name = "demo"
}

import {
  to = fastly_kvstore.cache
  id = "SYNTHETICID"
}

import {
  to = fastly_kvstore.cache
  id = "SYNTHETICID"
}
