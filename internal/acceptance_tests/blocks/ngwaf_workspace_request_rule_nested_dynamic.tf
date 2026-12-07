variable "groups" {
  type = list(object({
    group_operator = string
    conditions = list(object({
      field    = string
      operator = string
      value    = string
    }))
  }))
}

resource "fastly_ngwaf_workspace" "test" {
  name        = "{{.WORKSPACE_NAME}}"
  description = "Test NGWAF Workspace for nested dynamic blocks"
  mode        = "log"

  attack_signal_thresholds {}
}

resource "fastly_ngwaf_workspace_request_rule" "test" {
  workspace_id = fastly_ngwaf_workspace.test.id
  description  = "Nested dynamic blocks"
  enabled      = true

  dynamic "group_condition" {
    for_each = var.groups

    content {
      group_operator = group_condition.value.group_operator

      dynamic "condition" {
        for_each = group_condition.value.conditions

        content {
          field    = condition.value.field
          operator = condition.value.operator
          value    = condition.value.value
        }
      }
    }
  }

  action {
    type = "allow"
  }
}
