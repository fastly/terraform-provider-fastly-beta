package analyze

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafsignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspaceratelimitrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacerequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacesignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacetemplatedsignalrule"
)

// NGWAFRemoval drops a legacy attribute the target type does not have.
// When value is set, the attribute may only be dropped if it is that literal:
// any other value would carry meaning the target cannot represent.
type NGWAFRemoval struct {
	Parents []string
	Name    string
	value   *string
}

func (r NGWAFRemoval) path() string {
	return strings.Join(append(append([]string(nil), r.Parents...), r.Name), ".")
}

// Present reports whether the attribute appears under a static parent block.
// CheckNGWAF rejects dynamic parents, so they never need a removal.
func (r NGWAFRemoval) Present(resource *hclsyntax.Block) bool {
	for _, body := range ngwafParentBodies(resource, r.Parents) {
		if body.Attributes[r.Name] != nil {
			return true
		}
	}
	return false
}

var (
	ngwafExcludeSignal   = "exclude_signal"
	ngwafTemplatedSignal = "templated_signal"
	ngwafEmpty           = ""
)

// ngwafRemovals lists, per target type, the legacy attributes to drop. The
// split discriminator `type` is dropped from every split target; it already
// selected the target type.
var ngwafRemovals = func() map[string][]NGWAFRemoval {
	discriminator := NGWAFRemoval{Name: "type"}
	requestLogging := NGWAFRemoval{Name: "request_logging"}
	removals := map[string][]NGWAFRemoval{
		"fastly_ngwaf_request_rule":           {discriminator},
		"fastly_ngwaf_workspace_request_rule": {discriminator},
		"fastly_ngwaf_signal_rule": {
			discriminator, requestLogging,
			{Parents: []string{"action"}, Name: "type", value: &ngwafExcludeSignal},
		},
		"fastly_ngwaf_workspace_signal_rule": {
			discriminator, requestLogging,
			{Parents: []string{"action"}, Name: "type", value: &ngwafExcludeSignal},
		},
		"fastly_ngwaf_workspace_rate_limit_rule": {discriminator, requestLogging},
		// The legacy provider never sent applies_to; account signals always
		// apply to every workspace, so any value is safe to drop.
		"fastly_ngwaf_signal": {{Name: "applies_to"}},
		"fastly_ngwaf_workspace_templated_signal_rule": {
			discriminator, requestLogging,
			{Name: "description", value: &ngwafEmpty},
			{Parents: []string{"action"}, Name: "type", value: &ngwafTemplatedSignal},
		},
	}
	for _, kind := range []string{"ip", "string", "country", "wildcard", "signal"} {
		removals["fastly_ngwaf_"+kind+"_list"] = []NGWAFRemoval{discriminator}
		removals["fastly_ngwaf_workspace_"+kind+"_list"] = []NGWAFRemoval{discriminator}
	}
	return removals
}()

// NGWAFRemovals returns the legacy attributes the writer drops for target.
func NGWAFRemovals(target string) []NGWAFRemoval {
	return ngwafRemovals[target]
}

// ngwafUnsupported lists, per target type, legacy fields that the shared SDKv2
// rule schema accepted for every rule type but the split target cannot
// represent. Their presence blocks the resource instead of writing HCL that
// the target provider rejects.
var ngwafUnsupported = func() map[string][]NGWAFRemoval {
	rateLimit := NGWAFRemoval{Name: "rate_limit"}
	return map[string][]NGWAFRemoval{
		"fastly_ngwaf_workspace_request_rule":          {rateLimit},
		"fastly_ngwaf_workspace_signal_rule":           {rateLimit},
		"fastly_ngwaf_workspace_templated_signal_rule": {rateLimit},
	}
}()

// ngwafActionTypes lists, per rule target, the action types the target
// accepts. The shared SDKv2 rule schema accepted any action type and left its
// required fields optional, so both are checked before writing.
var ngwafActionTypes = map[string][]string{
	"fastly_ngwaf_request_rule":                    ngwafrequestrule.ActionTypes,
	"fastly_ngwaf_signal_rule":                     {ngwafsignalrule.ActionType},
	"fastly_ngwaf_workspace_request_rule":          ngwafworkspacerequestrule.ActionTypes,
	"fastly_ngwaf_workspace_rate_limit_rule":       ngwafworkspaceratelimitrule.ActionTypes,
	"fastly_ngwaf_workspace_signal_rule":           {ngwafworkspacesignalrule.ActionType},
	"fastly_ngwaf_workspace_templated_signal_rule": {ngwafworkspacetemplatedsignalrule.ActionType},
}

// CheckNGWAF returns why resource cannot be written as target, or nothing.
// analyze and migrate both report these, so neither reports READY for a
// resource the other blocks.
func CheckNGWAF(resource *hclsyntax.Block, target string) []string {
	var messages []string
	for _, field := range ngwafUnsupported[target] {
		if message := checkNGWAFUnsupported(resource, field, target); message != "" {
			messages = append(messages, message)
		}
	}
	messages = append(messages, checkNGWAFActions(resource, target)...)
	for _, removal := range ngwafRemovals[target] {
		if message := checkNGWAFRemoval(resource, removal); message != "" {
			messages = append(messages, message)
		}
	}
	return messages
}

func analyzeNGWAF(state *analysisState, block *hclsyntax.Block, rule compatibility.Rule) {
	for _, message := range CheckNGWAF(block, rule.Target) {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityError, RuleID: rule.ID, Range: block.TypeRange,
			Message:     message,
			Remediation: "Adjust the legacy configuration or migrate this resource manually.",
		})
	}
}

// ngwafParentBodies returns the bodies of the static blocks at parents.
func ngwafParentBodies(resource *hclsyntax.Block, parents []string) []*hclsyntax.Body {
	bodies := []*hclsyntax.Body{resource.Body}
	for _, parent := range parents {
		var next []*hclsyntax.Body
		for _, body := range bodies {
			for _, child := range body.Blocks {
				if child.Type == parent {
					next = append(next, child.Body)
				}
			}
		}
		bodies = next
	}
	return bodies
}

// checkNGWAFUnsupported returns why a field blocks migration to target, or "".
// A dynamic parent is already rejected by the ngwafRemovals check for
// action.type on every target listed in ngwafUnsupported.
func checkNGWAFUnsupported(resource *hclsyntax.Block, field NGWAFRemoval, target string) string {
	for _, body := range ngwafParentBodies(resource, field.Parents) {
		if body.Attributes[field.Name] != nil {
			return fmt.Sprintf("%s is not supported by %s; remove it before migrating", field.path(), target)
		}
		for _, child := range body.Blocks {
			if child.Type == field.Name || (child.Type == "dynamic" && len(child.Labels) == 1 && child.Labels[0] == field.Name) {
				return fmt.Sprintf("%s is not supported by %s; remove it before migrating", field.path(), target)
			}
		}
	}
	return ""
}

// ngwafAccountTargets are the account-scoped rule targets, whose actions
// cannot set the custom-response fields.
var ngwafAccountTargets = map[string]bool{
	"fastly_ngwaf_request_rule": true,
	"fastly_ngwaf_signal_rule":  true,
}

// checkNGWAFActions returns why the static action blocks of resource are
// invalid for target, using the target provider's own action-field rules.
// An action whose type is an expression, and dynamic action blocks, are left
// to the target provider, which validates them once their values are known.
func checkNGWAFActions(resource *hclsyntax.Block, target string) []string {
	allowed := ngwafActionTypes[target]
	if allowed == nil {
		return nil
	}
	declared := ngwafrule.ActionAttributeNames(allowed, ngwafAccountTargets[target])
	if len(allowed) > 1 {
		declared = append(declared, "type")
	}
	var actions []ngwafrule.ActionModel
	var messages []string
	for _, block := range resource.Body.Blocks {
		if block.Type != "action" {
			continue
		}
		attrs := block.Body.Attributes
		// Terraform rejects an undeclared argument whatever its value, even null.
		undeclared := false
		for _, name := range slices.Sorted(maps.Keys(attrs)) {
			if !slices.Contains(declared, name) && (name != "type" || len(allowed) != 1) {
				messages = append(messages, fmt.Sprintf("action.%s is not supported by %s; remove it before migrating", name, target))
				undeclared = true
			}
		}
		if undeclared {
			continue
		}
		action := ngwafrule.ActionModel{
			Type:             types.StringValue(allowed[0]),
			Signal:           ngwafStringValue(attrs["signal"]),
			AllowInteractive: ngwafBoolValue(attrs["allow_interactive"]),
			DeceptionType:    ngwafStringValue(attrs["deception_type"]),
			RedirectURL:      ngwafStringValue(attrs["redirect_url"]),
			ResponseCode:     ngwafInt64Value(attrs["response_code"]),
		}
		if len(allowed) > 1 {
			actionType := ngwafStringValue(attrs["type"])
			if actionType.IsNull() || actionType.IsUnknown() {
				continue
			}
			if !slices.Contains(allowed, actionType.ValueString()) {
				messages = append(messages, fmt.Sprintf("action.type %s is not supported by %s; use one of %s before migrating",
					strconv.Quote(actionType.ValueString()), target, strings.Join(allowed, ", ")))
				continue
			}
			action.Type = actionType
		}
		actions = append(actions, action)
	}
	missing := ngwafrule.MissingRequiredActionFields(actions)
	invalid := ngwafrule.InvalidActionFieldIndexes(actions, ngwafrule.ActionFields(ngwafAccountTargets[target]))
	for i, action := range actions {
		actionType := strconv.Quote(action.Type.ValueString())
		for _, field := range missing[i] {
			messages = append(messages, fmt.Sprintf("action.%s is required by %s for action type %s; set it before migrating",
				field, target, actionType))
		}
		for _, field := range invalid[i] {
			messages = append(messages, fmt.Sprintf("action.%s is not supported by %s for action type %s; remove it before migrating",
				field, target, actionType))
		}
	}
	return messages
}

// ngwafValue returns the static value of attr: null when attr is absent, and
// unknown when attr is an expression that needs evaluation context.
func ngwafValue(attr *hclsyntax.Attribute, typ cty.Type) (cty.Value, bool) {
	if attr == nil {
		return cty.NullVal(typ), true
	}
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || !value.IsWhollyKnown() {
		return cty.NilVal, false
	}
	value, err := convert.Convert(value, typ)
	if err != nil {
		return cty.NilVal, false
	}
	return value, true
}

func ngwafStringValue(attr *hclsyntax.Attribute) types.String {
	value, ok := ngwafValue(attr, cty.String)
	switch {
	case !ok:
		return types.StringUnknown()
	case value.IsNull():
		return types.StringNull()
	}
	return types.StringValue(value.AsString())
}

func ngwafBoolValue(attr *hclsyntax.Attribute) types.Bool {
	value, ok := ngwafValue(attr, cty.Bool)
	switch {
	case !ok:
		return types.BoolUnknown()
	case value.IsNull():
		return types.BoolNull()
	}
	return types.BoolValue(value.True())
}

func ngwafInt64Value(attr *hclsyntax.Attribute) types.Int64 {
	value, ok := ngwafValue(attr, cty.Number)
	switch {
	case !ok:
		return types.Int64Unknown()
	case value.IsNull():
		return types.Int64Null()
	}
	number, _ := value.AsBigFloat().Int64()
	return types.Int64Value(number)
}

// checkNGWAFRemoval returns why an attribute cannot be dropped safely, or "".
func checkNGWAFRemoval(resource *hclsyntax.Block, removal NGWAFRemoval) string {
	bodies := []*hclsyntax.Body{resource.Body}
	for _, parent := range removal.Parents {
		var next []*hclsyntax.Body
		for _, body := range bodies {
			for _, child := range body.Blocks {
				if child.Type == "dynamic" && len(child.Labels) == 1 && child.Labels[0] == parent {
					return fmt.Sprintf("dynamic %q blocks cannot be migrated: %s must be removed from each generated block", parent, removal.path())
				}
				if child.Type == parent {
					next = append(next, child.Body)
				}
			}
		}
		bodies = next
	}
	if removal.value == nil {
		return ""
	}
	for _, body := range bodies {
		attr := body.Attributes[removal.Name]
		if attr == nil {
			continue
		}
		value, known := ngwafLiteralString(attr.Expr)
		if !known || value != *removal.value {
			return fmt.Sprintf("%s must be the literal %s to migrate; the target resource cannot represent another value", removal.path(), strconv.Quote(*removal.value))
		}
	}
	return ""
}

func ngwafLiteralString(expr hclsyntax.Expression) (string, bool) {
	value, diags := expr.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String {
		return "", false
	}
	return value.AsString(), true
}
