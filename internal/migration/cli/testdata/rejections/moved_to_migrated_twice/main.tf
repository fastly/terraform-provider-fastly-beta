resource "fastly_service_vcl" "demo" {
  name = "demo"
}

moved {
  from = fastly_service_vcl.old
  to   = fastly_service_vcl.demo
}

moved {
  from = fastly_service_vcl.old
  to   = fastly_service_vcl.other
}
