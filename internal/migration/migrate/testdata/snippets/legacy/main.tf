variable "service_name" {
  type    = string
  default = "snippet-migration"
}

resource "fastly_service_vcl" "demo" {
  name          = var.service_name
  force_destroy = true

  domain {
    name = "${var.service_name}.example.com"
  }

  backend {
    name    = "origin"
    address = "www.example.com"
    port    = 443
  }

  vcl {
    name    = "main"
    content = file("${path.module}/vcl/main.vcl")
    main    = true
  }

  vcl {
    name    = "library"
    content = file("${path.module}/vcl/library.vcl")
  }

  snippet {
    name     = "static-header"
    type     = "recv"
    priority = 90
    content  = "set req.http.X-Static = \"active\";"
  }

  dynamicsnippet {
    name     = "dynamic-header"
    type     = "recv"
    priority = 110
  }
}
