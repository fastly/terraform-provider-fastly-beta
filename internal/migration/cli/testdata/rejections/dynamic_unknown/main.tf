resource "fastly_service_vcl" "demo" {
  name = "demo"

  dynamic "bogus_block" {
    for_each = []
    content {}
  }
}
