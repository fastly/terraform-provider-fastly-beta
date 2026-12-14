resource "fastly_ai_runtime_control_virtual_key" "test" {
  name          = "{{.NAME}}"
  provider_name = "Anthropic"
{{- if .EXPIRES_AT}}
  expires_at = "{{.EXPIRES_AT}}"
{{- end}}
{{- if .SECURITY_ACTION}}
  security_enabled = true
  security_action  = "{{.SECURITY_ACTION}}"
{{- end}}
{{- if .RPM_LIMIT}}
  rpm_limit = {{.RPM_LIMIT}}
{{- end}}
{{- if .SPEND_LIMIT}}
  spend_limit_enabled = {{.SPEND_LIMIT}}
{{- end}}
}
