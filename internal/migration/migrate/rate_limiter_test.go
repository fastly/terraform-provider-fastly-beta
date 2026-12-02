package migrate

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rateLimiterFixture(t *testing.T, scenario, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "rate_limiter", scenario, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPlanRateLimiterGolden(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"response", "other_actions"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, "main.tf", rateLimiterFixture(t, scenario, "legacy.tf"))
			result := newPlan(t, dir)
			if result.Blocked() || len(result.Moves) != 1 || len(result.Changes) != 2 {
				t.Fatalf("unexpected plan: moves=%v issues=%v findings=%v", result.Moves, result.Issues, result.Analysis.Findings)
			}
			got := changedFile(t, result, "main.tf")
			if got != rateLimiterFixture(t, scenario, "expected.tf") {
				t.Fatalf("rate limiter golden mismatch:\n%s", got)
			}
			requireStableAfterApply(t, dir, result)
		})
	}
}

func TestPlanRateLimiterBlocksUnsafeWrites(t *testing.T) {
	t.Parallel()
	const body = "content      = local.body"
	for _, tc := range []struct{ name, old, replacement string }{
		{"empty CSV item", "var.methods", `"GET,,POST"`},
		{"lowercase method", "var.methods", `"post"`},
		{"unsupported method spelling", "var.methods", `"M-SEARCH"`},
		{"spaces in client key", "req.http.Fastly-Client-IP,req.http.User-Agent", "req.http.Fastly-Client-IP, req.http.User-Agent"},
		{"empty client key", "req.http.Fastly-Client-IP,req.http.User-Agent", ""},
		{"target list", "var.methods", `["GET"]`},
		{"list-valued function", "var.methods", `split(",", var.methods)`},
		{"nonliteral target list", "var.methods", "[var.method]"},
		{"required null", "var.methods", "null"},
		{"missing limit", "rps_limit            = 100", ""},
		{"fractional limit", "rps_limit            = 100", "rps_limit = 10.5"},
		{"limit above max", "rps_limit            = 100", "rps_limit = 10001"},
		{"penalty below min", "penalty_box_duration = 30", "penalty_box_duration = 0"},
		{"unsupported window", "window_size          = 10", "window_size = 5"},
		{"unknown action", `action               = "response"`, "action = var.action"},
		{"unknown literal action", `action               = "response"`, `action = "drop"`},
		{"logger on inline response", "    response {", "    logger_type = \"https\"\n    response {"},
		{"response for log action", `action               = "response"`, `action = "log_only"`},
		{"missing named object", `action               = "response"`, `action = "response_object"`},
		{"unknown dictionary", `uri_dictionary_name  = "limited_urls"`, `uri_dictionary_name = "missing"`},
		{"unknown field", body, body + "\n      extra = 1"},
		{"missing response field", body, ""},
		{"target object", "    response {", "    response = {"},
		{"duplicate response", "    response {", "    response {}\n    response {"},
		{"labeled response", "    response {", "    response \"extra\" {"},
		{"dynamic response", "    response {", "    dynamic \"response\" {"},
		{"configured SDK ID", "    response {", "    ratelimiter_id = var.id\n    response {"},
		{"configured target ID", "    response {", "    rate_limiter_id = var.id\n    response {"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := rateLimiterFixture(t, "response", "legacy.tf")
			if !strings.Contains(source, tc.old) {
				t.Fatal("negative fixture no longer matches")
			}
			writeConfig(t, dir, "main.tf", strings.Replace(source, tc.old, tc.replacement, 1))
			before := readConfigFiles(t, dir)
			result := newPlan(t, dir)
			found := false
			for _, f := range result.Analysis.Findings {
				found = found || f.RuleID == "cdn-block-rate-limiter"
			}
			if !found || !result.Blocked() || len(result.Moves) != 0 || len(result.Changes) != 0 {
				t.Fatalf("expected rate limiter blocker, findings=%v issues=%v", result.Analysis.Findings, result.Issues)
			}
			if _, err := result.Apply(context.Background(), privateBackupDir(t)); err == nil || !maps.Equal(before, readConfigFiles(t, dir)) {
				t.Fatal("blocked migration permitted a write")
			}
		})
	}
}

func TestPlanRateLimiterPreservesResponseHeredoc(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := rateLimiterFixture(t, "response", "legacy.tf")
	source = strings.Replace(source, "content      = local.body", "content      = <<-BODY\n          ${local.body}\n            second line\n        BODY", 1)
	writeConfig(t, dir, "main.tf", source)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %v %v", result.Issues, result.Analysis.Findings)
	}
	start := strings.Index(source, "      # Preserve")
	end := strings.Index(source[start:], "\n    }") + start
	if !strings.Contains(changedFile(t, result, "main.tf"), "response = {\n"+source[start:end]+"\n    }") {
		t.Fatal("response body, comment or heredoc changed")
	}
}

func TestPlanRateLimiterExpressionReferences(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := rateLimiterFixture(t, "response", "legacy.tf")
	source = strings.Replace(source, "var.methods", `var.use_defaults ? join(",", var.verbs) : "GET"`, 1)
	writeConfig(t, dir, "main.tf", source)
	writeConfig(t, dir, "references.tf", `output "burst_id" {
  value = lookup({for limiter in fastly_service_vcl.demo.rate_limiter : limiter.name => limiter.ratelimiter_id}, "burst")
}
`)
	result := newPlan(t, dir)
	if result.Blocked() {
		t.Fatalf("blocked: %v %v", result.Analysis.Findings, result.Issues)
	}
	if got := changedFile(t, result, "main.tf"); !strings.Contains(got, `split(",", replace(var.use_defaults ? join(",", var.verbs) : "GET", " ", ""))`) {
		t.Fatalf("lost conditional CSV expression:\n%s", got)
	}
	if got := changedFile(t, result, "references.tf"); !strings.Contains(got, `lookup({for limiter in fastly_service_cdn_auto.demo.rate_limiter : limiter.name => limiter.rate_limiter_id}, "burst")`) {
		t.Fatalf("incorrect ID lookup:\n%s", got)
	}
	requireStableAfterApply(t, dir, result)
}
