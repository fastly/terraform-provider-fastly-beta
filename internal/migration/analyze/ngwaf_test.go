package analyze

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// checkNGWAFUnsupported leaves a dynamic parent block to the ngwafRemovals
// check, so every target with a nested unsupported field needs a removal
// under the same parent.
func TestNGWAFUnsupportedParentsAreCoveredByRemovals(t *testing.T) {
	t.Parallel()
	for target, fields := range ngwafUnsupported {
		for _, field := range fields {
			for _, parent := range field.Parents {
				covered := false
				for _, removal := range ngwafRemovals[target] {
					if len(removal.Parents) > 0 && removal.Parents[0] == parent {
						covered = true
					}
				}
				if !covered {
					t.Errorf("%s: no removal rejects a dynamic %q block for %s", target, parent, field.Name)
				}
			}
		}
	}
}

// Expressions are unknown to the provider's action checks, so they neither
// satisfy nor violate a rule until Terraform evaluates them.
func TestCheckNGWAFActionsAllowsValidAndUnknownValues(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"fastly_ngwaf_workspace_request_rule": `action {
  type   = "add_signal"
  signal = var.signal
}
action {
  type          = "block"
  redirect_url  = "https://example.com"
  response_code = "301"
}`,
		"fastly_ngwaf_workspace_signal_rule": `action {
  type   = "exclude_signal"
  signal = local.signal
}`,
		"fastly_ngwaf_request_rule": `action {
  type = var.kind
  redirect_url = "https://example.com"
}
dynamic "action" {
  for_each = []
  content {
    type = "exclude_signal"
  }
}`,
	}
	for target, body := range tests {
		source := "resource \"x\" \"y\" {\n" + body + "\n}\n"
		file, diags := hclsyntax.ParseConfig([]byte(source), "main.tf", hcl.Pos{Line: 1, Column: 1})
		if diags.HasErrors() {
			t.Fatal(diags)
		}
		block := file.Body.(*hclsyntax.Body).Blocks[0]
		if messages := checkNGWAFActions(block, target); len(messages) != 0 {
			t.Errorf("%s: unexpected messages %q", target, messages)
		}
	}
}
