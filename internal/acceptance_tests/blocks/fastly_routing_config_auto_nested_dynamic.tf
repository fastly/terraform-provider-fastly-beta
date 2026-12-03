variable "paths" {
  type = list(object({
    path = string
    rules = list(object({
      header = optional(string)
    }))
  }))
}

resource "fastly_routing_config_auto" "test" {
  name = "{{.ROUTING_CONFIG_NAME}}"

  dynamic "path" {
    for_each = var.paths

    content {
      path = path.value.path

      dynamic "rule" {
        for_each = path.value.rules

        content {
          action_type  = "service"
          action_value = {{.SERVICE_ID_REF}}

          dynamic "condition" {
            for_each = rule.value.header == null ? [] : [rule.value.header]

            content {
              type     = "header"
              key      = condition.value
              operator = "equals"
              value    = "true"
            }
          }
        }
      }
    }
  }
}
