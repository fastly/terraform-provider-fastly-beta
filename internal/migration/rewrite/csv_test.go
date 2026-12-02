package rewrite

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

func TestSplitCSVExpressionValues(t *testing.T) {
	t.Parallel()
	const input = `resource "example" "demo" {
  rate_limiter {
    client_key = var.enabled ? var.first : var.second
  }
}
`
	edit := SplitCSV{ResourceType: "example", ResourceName: "demo", Parent: "rate_limiter", Attribute: "client_key"}
	rendered, err := edit.apply([]byte(input), "main.tf")
	if err != nil {
		t.Fatal(err)
	}
	r, err := requireResource(rendered, "main.tf", "example", "demo")
	if err != nil {
		t.Fatal(err)
	}
	expr := r.Body.Blocks[0].Body.Attributes["client_key"].Expr
	for _, enabled := range []bool{true, false} {
		ctx := &hcl.EvalContext{
			Variables: map[string]cty.Value{"var": cty.ObjectVal(map[string]cty.Value{
				"enabled": cty.BoolVal(enabled),
				"first":   cty.StringVal("req.url,req.http.User-Agent,req.url"),
				"second":  cty.StringVal("req.method"),
			})},
			Functions: map[string]function.Function{"split": stdlib.SplitFunc, "replace": stdlib.ReplaceFunc},
		}
		got, ds := expr.Value(ctx)
		want := cty.ListVal([]cty.Value{cty.StringVal("req.method")})
		if enabled {
			want = cty.ListVal([]cty.Value{cty.StringVal("req.url"), cty.StringVal("req.http.User-Agent"), cty.StringVal("req.url")})
		}
		if ds.HasErrors() || !got.RawEquals(want) {
			t.Fatalf("enabled=%v: got %v, want %v (diagnostics %v)", enabled, got, want, ds)
		}
	}
}

func TestSplitCSVHeredocLineEndings(t *testing.T) {
	t.Parallel()
	for name, nl := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			source := strings.Join([]string{
				`resource "example" "demo" {`, "  rate_limiter {", "    client_key = <<CSV",
				"${var.first},second", "CSV", "    other = true", "  }", "}", "",
			}, nl)
			edit := SplitCSV{ResourceType: "example", ResourceName: "demo", Parent: "rate_limiter", Attribute: "client_key"}
			got, err := edit.apply([]byte(source), "main.tf")
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(source, "= <<CSV", `= split(",", replace(<<CSV`, 1)
			want = strings.Replace(want, nl+"CSV"+nl, nl+"CSV"+nl+`, " ", ""))`+nl, 1)
			if string(got) != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			if _, err := parseBody(got, "main.tf"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
