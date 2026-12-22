resource "fastly_service_compute" "demo" {
  name = "compute-products-migration"

  domain {
    name = "compute-products-migration.example.com"
  }

  package {
    filename = "package.tar.gz"
  }

  # Every product moves to its own resource.
  product_enablement {
    name                  = "products"
    api_discovery         = true
    domain_inspector      = true
    fanout                = true
    log_explorer_insights = true
    websockets            = false

    bot_management {
      enabled      = true
      contentguard = "off"
    }

    ddos_protection {
      enabled = true
      mode    = "block"
    }

    ngwaf {
      enabled      = true
      workspace_id = "ws-123"
    }
  }
}
