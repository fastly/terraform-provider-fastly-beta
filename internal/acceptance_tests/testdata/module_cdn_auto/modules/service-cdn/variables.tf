variable "name" {
  type = string
}

variable "subdomain" {
  type = string
}

variable "backends" {
  type = list(object({
    name    = string
    address = string
  }))
}
