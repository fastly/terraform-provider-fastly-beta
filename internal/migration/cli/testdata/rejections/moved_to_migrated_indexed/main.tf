resource "fastly_service_vcl" "demo" {
  name = "demo"
}

moved {
  from = fastly_service_vcl.old[var.key]
  to   = fastly_service_vcl.demo
}
