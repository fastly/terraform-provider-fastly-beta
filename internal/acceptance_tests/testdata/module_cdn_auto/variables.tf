variable "prefix" {
  type = string
}

variable "domain_suffix" {
  type = string
}

variable "backends" {
  type = list(object({
    name    = string
    address = string
  }))
}
