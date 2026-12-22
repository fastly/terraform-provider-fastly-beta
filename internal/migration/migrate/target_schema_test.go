package migrate

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/fastly/terraform-provider-fastly-beta/internal/provider"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

var targetSchemas = sync.OnceValues(func() (map[string]schema.Schema, error) {
	ctx := context.Background()
	schemas := make(map[string]schema.Schema)
	for _, newResource := range provider.New().Resources(ctx) {
		r := newResource()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "fastly"}, &metadata)
		var response resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &response)
		if response.Diagnostics.HasError() {
			return nil, fmt.Errorf("%s schema: %v", metadata.TypeName, response.Diagnostics)
		}
		schemas[metadata.TypeName] = response.Schema
	}
	return schemas, nil
})

// requireTargetSchemaShape checks that every Fastly resource in a golden file uses
// only attributes and blocks the provider schema defines, and sets every
// required attribute, so a golden cannot encode HCL the target rejects.
func requireTargetSchemaShape(t *testing.T, source string) {
	t.Helper()
	schemas, err := targetSchemas()
	if err != nil {
		t.Fatal(err)
	}
	parsed, diags := hclsyntax.ParseConfig([]byte(source), "expected.tf", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("golden is not valid HCL: %v", diags)
	}
	body, ok := parsed.Body.(*hclsyntax.Body)
	if !ok {
		t.Fatal("expected native HCL body")
	}
	for _, block := range body.Blocks {
		if block.Type != "resource" || len(block.Labels) != 2 || !strings.HasPrefix(block.Labels[0], "fastly_") {
			continue
		}
		target, ok := schemas[block.Labels[0]]
		if !ok {
			t.Errorf("golden uses unknown resource type %s", block.Labels[0])
			continue
		}
		requireBodyShape(t, block.Labels[0], block.Body, target.Attributes, target.Blocks, true)
	}
}

// resourceMetaArguments are Terraform meta-arguments, not provider schema.
var resourceMetaArguments = map[string]bool{
	"count": true, "for_each": true, "provider": true, "depends_on": true,
	"lifecycle": true, "connection": true, "provisioner": true,
}

func requireBodyShape(t *testing.T, path string, body *hclsyntax.Body, attributes map[string]schema.Attribute, blocks map[string]schema.Block, top bool) {
	t.Helper()
	for name := range body.Attributes {
		if top && resourceMetaArguments[name] {
			continue
		}
		attribute, ok := attributes[name]
		if !ok {
			t.Errorf("%s.%s is not in the target schema", path, name)
			continue
		}
		if !attribute.IsRequired() && !attribute.IsOptional() {
			t.Errorf("%s.%s is computed-only in the target schema", path, name)
		}
	}
	for name, attribute := range attributes {
		if attribute.IsRequired() && body.Attributes[name] == nil {
			t.Errorf("%s.%s is required by the target schema", path, name)
		}
	}
	for _, child := range body.Blocks {
		if top && resourceMetaArguments[child.Type] {
			continue
		}
		block, ok := blocks[child.Type]
		if !ok {
			t.Errorf("%s.%s block is not in the target schema", path, child.Type)
			continue
		}
		var object schema.NestedBlockObject
		switch b := block.(type) {
		case schema.ListNestedBlock:
			object = b.NestedObject
		case schema.SetNestedBlock:
			object = b.NestedObject
		case schema.SingleNestedBlock:
			object = schema.NestedBlockObject{Attributes: b.Attributes, Blocks: b.Blocks}
		default:
			t.Fatalf("%s.%s: unexpected block type %T", path, child.Type, block)
		}
		requireBodyShape(t, path+"."+child.Type, child.Body, object.Attributes, object.Blocks, false)
	}
}
