module "www" {
  source    = "../service_cdn_auto_module_child"
  name      = "${var.prefix}-www"
  subdomain = "www-${var.domain_suffix}"
  backends  = var.backends
}

module "api" {
  source    = "../service_cdn_auto_module_child"
  name      = "${var.prefix}-api"
  subdomain = "api-${var.domain_suffix}"
  backends  = var.backends
}
