package migrate

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/migration/compatibility"
	"github.com/fastly/terraform-provider-fastly-beta/internal/provider"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func TestSensitiveBodyFailsClosed(t *testing.T) {
	t.Parallel()
	var nilSyntaxBody *hclsyntax.Body
	for _, tc := range []struct {
		name string
		body hcl.Body
		want bool
	}{
		{"nil body", nil, true},
		{"typed nil syntax body", nilSyntaxBody, true},
		{"unexpected body type", hcl.EmptyBody(), true},
		{"empty native body", &hclsyntax.Body{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := sensitiveBody(tc.body, ""); got != tc.want {
				t.Errorf("sensitiveBody() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestContainsSensitiveConfiguration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		files map[string][]byte
		want  bool
	}{
		{"empty inventory", nil, false},
		{"ordinary HCL", map[string][]byte{"main.tf": []byte("name = \"example\"\n")}, false},
		{"invalid HCL", map[string][]byte{"main.tf": []byte("name =\n")}, true},
		{"nested credential in another file", map[string][]byte{
			"main.tf":              []byte("name = \"example\"\n"),
			"modules/edge/main.tf": []byte("backend {\n  ssl_client_key = local.key\n}\n"),
		}, true},
		{"NGWAF alert key", map[string][]byte{"main.tf": []byte("resource \"fastly_ngwaf_alert_jira_integration\" \"j\" {\n  key = \"v\"\n}\n")}, true},
		{"key on an unrelated resource", map[string][]byte{"main.tf": []byte("resource \"fastly_kvstore\" \"k\" {\n  key = \"v\"\n}\n")}, false},
		{"healthcheck headers", map[string][]byte{"main.tf": []byte("resource \"fastly_service_vcl\" \"s\" {\n  healthcheck {\n    headers = [\"v\"]\n  }\n}\n")}, true},
		{"headers outside a healthcheck", map[string][]byte{"main.tf": []byte("resource \"fastly_service_vcl\" \"s\" {\n  request_setting {\n    headers = [\"v\"]\n  }\n}\n")}, false},
		{"dynamic healthcheck headers", map[string][]byte{"main.tf": []byte("resource \"fastly_service_cdn_auto\" \"s\" {\n  dynamic \"healthcheck\" {\n    for_each = [1]\n    content {\n      headers = [\"v\"]\n    }\n  }\n}\n")}, true},
		{"dynamic logging block", map[string][]byte{"main.tf": []byte("resource \"fastly_service_cdn_auto\" \"s\" {\n  dynamic \"logging_s3\" {\n    for_each = [1]\n    content {\n      name = \"v\"\n    }\n  }\n}\n")}, true},
		{"dynamic block with unexpected labels", map[string][]byte{"main.tf": []byte("resource \"fastly_service_cdn_auto\" \"s\" {\n  dynamic \"a\" \"b\" {\n    content {}\n  }\n}\n")}, true},
		{"dynamic headers outside a healthcheck", map[string][]byte{"main.tf": []byte("resource \"fastly_service_cdn_auto\" \"s\" {\n  dynamic \"request_setting\" {\n    for_each = [1]\n    content {\n      headers = [\"v\"]\n    }\n  }\n}\n")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := containsSensitiveConfiguration(tc.files); got != tc.want {
				t.Errorf("containsSensitiveConfiguration() = %t, want %t", got, tc.want)
			}
		})
	}
}

// pathSegment is one step of an attribute path: a nested block, or an
// attribute (possibly an object-valued nested attribute).
type pathSegment struct {
	name  string
	block bool
}

// sensitivePaths returns, for every provider resource, the path to each
// sensitive attribute that is not already inside a sensitive attribute.
func sensitivePaths(t *testing.T) map[string][]pathSegment {
	t.Helper()
	ctx := context.Background()
	paths := make(map[string][]pathSegment)
	var walkAttributes func(prefix string, segments []pathSegment, attributes map[string]schema.Attribute)
	var walkBlocks func(prefix string, segments []pathSegment, blocks map[string]schema.Block)
	walkAttributes = func(prefix string, segments []pathSegment, attributes map[string]schema.Attribute) {
		for name, attribute := range attributes {
			path := append(append([]pathSegment{}, segments...), pathSegment{name: name})
			if attribute.IsSensitive() {
				paths[prefix+"."+name] = path
				continue
			}
			if nested, ok := attribute.(schema.NestedAttribute); ok {
				object, ok := nested.GetNestedObject().(schema.NestedAttributeObject)
				if !ok {
					t.Fatalf("%s.%s: unexpected nested object type %T", prefix, name, nested.GetNestedObject())
				}
				walkAttributes(prefix+"."+name, path, object.Attributes)
			}
		}
	}
	walkBlocks = func(prefix string, segments []pathSegment, blocks map[string]schema.Block) {
		for name, block := range blocks {
			var object schema.NestedBlockObject
			switch b := block.(type) {
			case schema.ListNestedBlock:
				object = b.NestedObject
			case schema.SetNestedBlock:
				object = b.NestedObject
			case schema.SingleNestedBlock:
				object = schema.NestedBlockObject{Attributes: b.Attributes, Blocks: b.Blocks}
			default:
				t.Fatalf("%s.%s: unexpected block type %T", prefix, name, block)
			}
			path := append(append([]pathSegment{}, segments...), pathSegment{name: name, block: true})
			walkAttributes(prefix+"."+name, path, object.Attributes)
			walkBlocks(prefix+"."+name, path, object.Blocks)
		}
	}
	for _, newResource := range provider.New().Resources(ctx) {
		r := newResource()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "fastly"}, &metadata)
		var response resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &response)
		if response.Diagnostics.HasError() {
			t.Fatalf("%s schema: %v", metadata.TypeName, response.Diagnostics)
		}
		walkAttributes(metadata.TypeName, nil, response.Schema.Attributes)
		walkBlocks(metadata.TypeName, nil, response.Schema.Blocks)
	}
	return paths
}

func sensitiveResourceHCL(resourceType string, path []pathSegment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "resource %q \"t\" {\n", resourceType)
	for _, segment := range path[:len(path)-1] {
		if segment.block {
			fmt.Fprintf(&b, "%s {\n", segment.name)
		} else {
			fmt.Fprintf(&b, "%s = {\n", segment.name)
		}
	}
	fmt.Fprintf(&b, "%s = \"SYNTHETIC_VALUE\"\n", path[len(path)-1].name)
	b.WriteString(strings.Repeat("}\n", len(path)))
	return b.String()
}

// Every attribute the provider marks sensitive, and every source attribute
// that migrates into one, must withhold the source diff.
func TestSensitiveDetectionCoversProviderCredentials(t *testing.T) {
	t.Parallel()
	paths := sensitivePaths(t)
	cases := make(map[string]string)
	for name, path := range paths {
		resourceType, _, _ := strings.Cut(name, ".")
		cases[name] = sensitiveResourceHCL(resourceType, path)
	}
	for _, rule := range compatibility.Default().All() {
		if rule.Kind != compatibility.ConstructAttribute || strings.ContainsAny(rule.Legacy, "<*") {
			continue
		}
		sensitive := false
		for prefix := range paths {
			if rule.Target == prefix || strings.HasPrefix(rule.Target, prefix+".") {
				sensitive = true
			}
		}
		if !sensitive {
			continue
		}
		parts := strings.Split(rule.Legacy, ".")
		var path []pathSegment
		for _, part := range parts[1 : len(parts)-1] {
			path = append(path, pathSegment{name: part, block: true})
		}
		path = append(path, pathSegment{name: parts[len(parts)-1]})
		cases[rule.Legacy] = sensitiveResourceHCL(parts[0], path)
	}
	if len(cases) == 0 {
		t.Fatal("found no sensitive provider attributes")
	}
	for name, source := range cases {
		if !containsSensitiveConfiguration(map[string][]byte{"main.tf": []byte(source)}) {
			t.Errorf("%s is not treated as sensitive:\n%s", name, source)
		}
	}
}
