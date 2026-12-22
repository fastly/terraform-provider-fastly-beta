resource "fastly_service_vcl" "demo" {
  name = "demo"

  product_enablement {
    bogus_product = true
  }
}
