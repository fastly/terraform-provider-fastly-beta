terraform {
  required_providers {
    fastly = {
      source = "fastly/fastly"
    }
  }
}

variable "workspace_id" {
  type = string
}

provider "fastly" {
  alias = "edge"
}

data "fastly_compute_acls" "all" {
  provider = fastly.edge
}

data "fastly_ngwaf_account_signals" "account" {}

data "fastly_ngwaf_workspace_signals" "workspace" {
  workspace_id = var.workspace_id
}

data "fastly_ngwaf_alert_slack_integration" "slack" {
  workspace_id = var.workspace_id
}

data "fastly_datacenters" "all" {}
