resource "fastly_service_vcl" "demo" {
  name = "demo"

  dynamic "backend" "extra" {
    for_each = []
    content {}
  }
}
