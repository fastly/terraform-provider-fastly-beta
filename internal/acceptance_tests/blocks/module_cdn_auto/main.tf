module "www" {
  source    = "../module_cdn_auto_service"
  name      = "${var.prefix}-www"
  subdomain = "www-${var.domain_suffix}"
  backends  = var.backends
}

module "api" {
  source    = "../module_cdn_auto_service"
  name      = "${var.prefix}-api"
  subdomain = "api-${var.domain_suffix}"
  backends  = var.backends
}
