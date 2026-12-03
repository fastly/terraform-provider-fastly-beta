variable "prefix" {
  type = string
}

variable "domains" {
  type = list(string)
}

resource "fastly_service_cdn_auto" "counted" {
  count = length(var.domains)

  name          = "${var.prefix}-count-${count.index}"
  force_destroy = true

  domain {
    name = var.domains[count.index]
  }
}
