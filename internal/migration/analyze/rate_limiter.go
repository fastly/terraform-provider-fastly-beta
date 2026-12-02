package analyze

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	fastly "github.com/fastly/go-fastly/v19/fastly"
)

var rateLimitMethod = regexp.MustCompile(`^[A-Z]+$`)

func analyzeRateLimiter(state *analysisState, b *hclsyntax.Block, service *hclsyntax.Body) {
	reject := func(r hcl.Range, message string) {
		state.result.Findings = append(state.result.Findings, Finding{
			Severity: SeverityError, RuleID: "cdn-block-rate-limiter", Range: r,
			Message: message, Remediation: "Review the legacy rate_limiter configuration before migrating.",
		})
	}
	require := func(block *hclsyntax.Block, names ...string) {
		for _, name := range names {
			if block.Body.Attributes[name] == nil {
				reject(block.TypeRange, fmt.Sprintf("Missing required %s field %q.", block.Type, name))
			}
		}
	}
	require(b, "name", "action", "client_key", "http_methods", "penalty_box_duration", "rps_limit", "window_size")
	responseCount := 0
	for _, child := range b.Body.Blocks {
		if child.Type != "response" || len(child.Labels) != 0 {
			reject(child.TypeRange, "Only an unlabeled static response block can be converted.")
			continue
		}
		responseCount++
		if responseCount > 1 || len(child.Body.Blocks) != 0 {
			reject(child.TypeRange, "A rate limiter accepts one response object with scalar fields.")
		}
		require(child, "content", "content_type", "status")
		for name, attr := range child.Body.Attributes {
			switch name {
			case "content", "content_type", "status":
				v, ds := attr.Expr.Value(nil)
				if !ds.HasErrors() && (v.IsNull() || (name == "status" && !rateLimitInteger(v)) ||
					(name != "status" && v.Type() != cty.String)) {
					reject(attr.NameRange, "Invalid literal value in rate limiter response.")
				}
			default:
				reject(attr.NameRange, "Unrecognized rate limiter response field.")
			}
		}
	}

	for name, attr := range b.Body.Attributes {
		switch name {
		case "ratelimiter_id", "rate_limiter_id":
			reject(attr.NameRange, "The rate limiter ID is computed-only.")
			continue
		case "name", "action", "client_key", "http_methods", "feature_revision", "logger_type",
			"penalty_box_duration", "response_object_name", "rps_limit", "uri_dictionary_name", "window_size":
		default:
			reject(attr.NameRange, "Unrecognized rate limiter field or target object in legacy configuration.")
			continue
		}
		v, ds := attr.Expr.Value(nil)
		if ds.HasErrors() || !v.IsKnown() {
			if (name == "client_key" || name == "http_methods") && !rateLimitStringExpression(attr.Expr) {
				reject(attr.NameRange, "Cannot establish a string expression for this legacy CSV field.")
			}
			if name == "action" {
				reject(attr.NameRange, "An unknown action cannot establish the required rate limiter response shape.")
			}
			switch attr.Expr.(type) {
			case *hclsyntax.TupleConsExpr, *hclsyntax.ObjectConsExpr, *hclsyntax.ForExpr:
				reject(attr.NameRange, "A legacy rate limiter field requires a scalar expression.")
			}
			continue
		}
		optional := name == "feature_revision" || name == "logger_type" || name == "uri_dictionary_name" || name == "response_object_name"
		if v.IsNull() {
			if !optional {
				reject(attr.NameRange, "Required rate limiter field is null.")
			}
			continue
		}
		if !validRateLimitValue(name, v, b, service, responseCount) {
			reject(attr.NameRange, fmt.Sprintf("Rate limiter %q has a value or response shape incompatible with the target.", name))
		}
	}
}

func validRateLimitValue(name string, v cty.Value, b *hclsyntax.Block, service *hclsyntax.Body, responses int) bool {
	switch name {
	case "rps_limit", "window_size", "penalty_box_duration", "feature_revision":
		if !rateLimitInteger(v) {
			return false
		}
		n, _ := v.AsBigFloat().Int64()
		switch name {
		case "rps_limit":
			return n >= 10 && n <= 10000
		case "window_size":
			return n == 1 || n == 10 || n == 60
		case "penalty_box_duration":
			return n >= 1 && n <= 60
		default:
			return n > 0 // SDKv2 omits nonpositive feature revisions.
		}
	}
	if v.Type() != cty.String {
		return false
	}
	s := v.AsString()
	switch name {
	case "client_key", "http_methods":
		for _, item := range strings.Split(s, ",") {
			if item == "" || strings.IndexFunc(item, unicode.IsSpace) >= 0 || (name == "http_methods" && !rateLimitMethod.MatchString(item)) {
				return false
			}
		}
		return true
	case "action":
		configured := func(field string) bool {
			attr := b.Body.Attributes[field]
			if attr == nil {
				return false
			}
			value, diags := attr.Expr.Value(nil)
			return diags.HasErrors() || !value.IsNull()
		}
		hasObject := configured("response_object_name")
		if s != "log_only" && configured("logger_type") {
			return false
		}
		switch s {
		case "response":
			return responses == 1 && !hasObject
		case "response_object":
			return responses == 0 && hasObject
		case "log_only":
			return responses == 0 && !hasObject
		default:
			return false
		}
	case "uri_dictionary_name":
		return rateLimitReference(service, "dictionary", s)
	case "response_object_name":
		return rateLimitReference(service, "response_object", s)
	case "logger_type":
		return slices.Contains(fastly.ERLLoggers, fastly.ERLLogger(s))
	default:
		return strings.TrimSpace(s) != ""
	}
}

func rateLimitInteger(v cty.Value) bool {
	if v.IsNull() || !v.IsKnown() || v.Type() != cty.Number {
		return false
	}
	_, accuracy := v.AsBigFloat().Int64()
	return accuracy == big.Exact
}

// A computed container name can resolve to the reference during planning.
func rateLimitReference(service *hclsyntax.Body, kind, name string) bool {
	if name == "" {
		return false
	}
	for _, block := range service.Blocks {
		if block.Type != kind {
			continue
		}
		if attr := block.Body.Attributes["name"]; attr != nil {
			v, ds := attr.Expr.Value(nil)
			if ds.HasErrors() || !v.IsKnown() || (v.Type() == cty.String && !v.IsNull() && v.AsString() == name) {
				return true
			}
		}
	}
	return false
}

// For runtime CSV values, preserve scalar references and string-producing
// expressions without evaluating Terraform functions or reading files.
func rateLimitStringExpression(expr hclsyntax.Expression) bool {
	switch e := expr.(type) {
	case *hclsyntax.ScopeTraversalExpr, *hclsyntax.RelativeTraversalExpr, *hclsyntax.IndexExpr,
		*hclsyntax.TemplateExpr:
		return true
	case *hclsyntax.TemplateWrapExpr:
		return rateLimitStringExpression(e.Wrapped)
	case *hclsyntax.ParenthesesExpr:
		return rateLimitStringExpression(e.Expression)
	case *hclsyntax.ConditionalExpr:
		return rateLimitStringExpression(e.TrueResult) && rateLimitStringExpression(e.FalseResult)
	case *hclsyntax.FunctionCallExpr:
		return slices.Contains([]string{"join", "format", "tostring", "upper", "lower", "replace", "trimspace", "chomp"}, e.Name)
	default:
		return false
	}
}
