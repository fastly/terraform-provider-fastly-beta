resource "fastly_ngwaf_signal" "test" {
  name        = "{{.SIGNAL_NAME}}"
  description = "Terraform account signal lifecycle updated"
}
