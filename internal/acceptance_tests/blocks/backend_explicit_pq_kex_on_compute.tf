resource "fastly_service_backend" "origin" {
  service_id        = fastly_service_compute.test.id
  version           = {{.SERVICE_VERSION}}
  name              = "{{.BACKEND_NAME}}"
  address           = "api.example.com"
  ssl_enable_pq_kex = "true"
}
