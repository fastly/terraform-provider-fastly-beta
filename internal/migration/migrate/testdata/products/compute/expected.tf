resource "fastly_service_compute_auto" "demo" {
  name = "compute-products-migration"

  domain {
    name = "compute-products-migration.example.com"
  }

  package {
    filename = "package.tar.gz"
  }

  # Every product moves to its own resource.
}
