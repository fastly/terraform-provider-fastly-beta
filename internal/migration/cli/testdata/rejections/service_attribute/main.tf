resource "fastly_service_vcl" "demo" {
  name = "demo"
  bogus_setting = true
}
