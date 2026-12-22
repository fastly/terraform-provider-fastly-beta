resource "fastly_service_vcl" "demo" {
  name = "demo"
}

moved {
  from = fastly_service_vcl.demo
  to   = fastly_service_cdn_auto.other
}
