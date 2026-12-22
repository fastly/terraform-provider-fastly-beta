resource "fastly_service_cdn_auto" "demo" {
  name = "cdn-products-migration"

  domain {
    name = "cdn-products-migration.example.com"
  }

  # Every product moves to its own resource.
}
