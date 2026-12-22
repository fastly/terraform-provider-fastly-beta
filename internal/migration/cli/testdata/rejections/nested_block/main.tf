resource "fastly_service_vcl" "demo" {
  name = "demo"

  backend {
    name    = "origin"
    address = "example.com"

    bogus {}
  }
}
