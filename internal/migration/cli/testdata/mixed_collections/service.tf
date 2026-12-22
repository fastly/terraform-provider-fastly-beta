variable "service_name" {
  type    = string
  default = "cdn-containers-migration"
}

resource "fastly_service_cdn_auto" "demo" {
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

  acl {
    name = "a_trusted"
  }

  dictionary {
    name       = "a_config"
    write_only = false
  }

  # The deletion guard must follow the name when the CLI sorts these blocks.
  acl {
    name          = "z_blocked"
    force_destroy = true
  }

  dictionary {
    name = "b_settings"
  }

  dictionary {
    name          = "z_private"
    write_only    = true
    force_destroy = true
  }
}

output "acl_ids" {
  value = { for a in fastly_service_cdn_auto.demo.acl : a.name => a.acl_id }
}

output "dictionary_ids" {
  value = { for d in fastly_service_cdn_auto.demo.dictionary : d.name => d.dictionary_id }
}
