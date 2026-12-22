resource "fastly_service_vcl" "demo" {
  name = "demo"
}

resource "fastly_service_cdn_auto" "demo" {
  name = "demo"
}
