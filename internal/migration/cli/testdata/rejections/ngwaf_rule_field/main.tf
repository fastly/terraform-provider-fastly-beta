resource "fastly_ngwaf_workspace_rule" "demo" {
  workspace_id = "ws"
  type         = "signal"
  description  = "rule"
  enabled      = true

  condition {
    field    = "path"
    operator = "equals"
    value    = "/"
  }

  action {
    type         = "exclude_signal"
    signal       = "XSS"
    redirect_url = "https://example.com"
  }
}
