resource "fastly_service_vcl" "demo" {
  name = "cdn-products-migration"

  domain {
    name = "cdn-products-migration.example.com"
  }

  # Every product moves to its own resource.
  product_enablement {
    name                  = "products"
    api_discovery         = true
    brotli_compression    = true
    domain_inspector      = true
    image_optimizer       = true
    log_explorer_insights = true
    origin_inspector      = true
    websockets            = false

    bot_management {
      enabled      = true
      contentguard = "on"
    }

    ddos_protection {
      enabled = true
      mode    = "log"
    }

    ngwaf {
      enabled      = true
      workspace_id = "ws-123"
      traffic_ramp = 25
    }
  }
}
