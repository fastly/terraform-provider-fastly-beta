resource "fastly_service_backend" "origin" {
  service_id = fastly_service_cdn.test.id
  version    = 1
  name       = "{{.BACKEND_NAME}}"
  address    = "example.s3.us-east-1.amazonaws.com"
{{.IAM_INVALID}}
}
