package analyze

import (
	"maps"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafsignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspaceratelimitrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacerequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacesignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacetemplatedsignalrule"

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
}
action {
  type         = "allow"
  redirect_url = null
}`,
		"fastly_ngwaf_workspace_signal_rule": `action {
  type   = "exclude_signal"
  signal = local.signal
}`,
		"fastly_ngwaf_request_rule": `action {
  type   = var.kind
  signal = "XSS"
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

// checkNGWAFActions treats ActionAttributeNames as the declared action
// attributes, so they must match each target's real action block.
func TestNGWAFActionAttributeNamesMatchTargetSchemas(t *testing.T) {
	t.Parallel()
	targets := map[string]resource.Resource{
		"fastly_ngwaf_request_rule":                    ngwafrequestrule.NewResource(),
		"fastly_ngwaf_signal_rule":                     ngwafsignalrule.NewResource(),
		"fastly_ngwaf_workspace_request_rule":          ngwafworkspacerequestrule.NewResource(),
		"fastly_ngwaf_workspace_rate_limit_rule":       ngwafworkspaceratelimitrule.NewResource(),
		"fastly_ngwaf_workspace_signal_rule":           ngwafworkspacesignalrule.NewResource(),
		"fastly_ngwaf_workspace_templated_signal_rule": ngwafworkspacetemplatedsignalrule.NewResource(),
	}
	if len(targets) != len(ngwafActionTypes) {
		t.Fatalf("checked %d targets, ngwafActionTypes has %d", len(targets), len(ngwafActionTypes))
	}
	for target, r := range targets {
		var response resource.SchemaResponse
		r.Schema(t.Context(), resource.SchemaRequest{}, &response)
		block, ok := response.Schema.Blocks["action"].(schema.ListNestedBlock)
		if !ok {
			t.Fatalf("%s has no action list block", target)
		}
		got := slices.Sorted(maps.Keys(block.NestedObject.Attributes))
		allowed := ngwafActionTypes[target]
		want := ngwafrule.ActionAttributeNames(allowed, ngwafAccountTargets[target])
		if len(allowed) > 1 {
			want = append(want, "type")
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s action attributes = %v, want %v", target, got, want)
		}
	}
}
