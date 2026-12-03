resource "fastly_service_compute_auto" "www" {
  name          = var.name
  force_destroy = true

  domain {
    name = var.domain
  }

  package {
    filename = var.package_path
  }
}

output "id" {
  value = fastly_service_compute_auto.www.id
}

output "active_version" {
  value = fastly_service_compute_auto.www.active_version
}
