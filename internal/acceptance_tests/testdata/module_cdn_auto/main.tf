module "www" {
  source    = "./modules/service-cdn"
  name      = "${var.prefix}-www"
  subdomain = "www-${var.domain_suffix}"
  backends  = var.backends
}

module "api" {
  source    = "./modules/service-cdn"
  name      = "${var.prefix}-api"
  subdomain = "api-${var.domain_suffix}"
  backends  = var.backends
}
