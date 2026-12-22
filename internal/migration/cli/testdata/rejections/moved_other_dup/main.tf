resource "fastly_service_vcl" "demo" {
  name = "demo"
}

moved {
  from = fastly_kvstore.old
  to   = fastly_kvstore.cache
}

moved {
  from = fastly_kvstore.old
  to   = fastly_kvstore.other
}
