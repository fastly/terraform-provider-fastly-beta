resource "fastly_service_backend" "origin" {
  service_id  = {{.SERVICE_REF}}
  version     = {{.SERVICE_VERSION}}
  name        = "{{.BACKEND_NAME}}"
  address     = "example.s3.{{.IAM_REGION}}.amazonaws.com"
  port        = 443
  use_ssl     = true
  iam_vendor  = "aws"
  iam_product = "s3"
  iam_region  = "{{.IAM_REGION}}"
  authentication = {
{{.IAM_AUTHENTICATION}}
  }
}
