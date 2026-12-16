resource "fastly_acl" "example" {
  name = "example"
}

resource "fastly_service_compute_auto" "demo" {
  name = "migration-test"

  domain {
    name = "migration.example.invalid"
  }

  package {
    filename = "package.tar.gz"
  }

  resource_link {
    name        = "example"
    resource_id = fastly_acl.example.id
  }
}
