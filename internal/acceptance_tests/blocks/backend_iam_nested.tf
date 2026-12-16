backend {
  name              = "{{.BACKEND_NAME}}"
  address           = "example.s3.us-east-1.amazonaws.com"
  port              = 443
  use_ssl           = true
  ssl_cert_hostname = "example.s3.us-east-1.amazonaws.com"
  ssl_sni_hostname  = "example.s3.us-east-1.amazonaws.com"
  iam_vendor        = "aws"
  iam_product       = "s3"
  iam_region        = "us-east-1"
  authentication = {
    iam_role        = "arn:aws:iam::123456789012:role/tf-test-role"
    iam_external_id = "{{.IAM_EXTERNAL_ID}}"
  }
}
