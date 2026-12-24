package servicecomputeauto

import (
	"context"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/fastly/go-fastly/v19/fastly"

	"github.com/fastly/terraform-provider-fastly-beta/internal/legacystate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingfos"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingftp"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingsftp"
)

type legacyGzipEndpoint struct {
	name  string
	level *int64
}

func gzipLevel(n int64) *int64 { return &n }

// Explicit 0, the -1 sentinel SDKv2 stores with a codec, a null level and an
// explicit 6, listed out of order to check the hints are sorted by name.
var legacyGzipEndpoints = []legacyGzipEndpoint{
	{"zero", gzipLevel(0)}, {"codec", gzipLevel(-1)}, {"default", nil}, {"six", gzipLevel(6)},
}

func moveLegacyComputeLoggingGzip(t *testing.T, endpoints map[string][]legacyGzipEndpoint) resource.MoveStateResponse {
	t.Helper()
	ctx := context.Background()
	r := NewResource().(*Resource)
	mover := legacyServiceComputeSchemaV0Mover(ctx, t, r)
	sourceState := newLegacyMoveSourceState(t, mover)
	objectType := sourceState.Raw.Type().(tftypes.Object)
	var values map[string]tftypes.Value
	if err := sourceState.Raw.As(&values); err != nil {
		t.Fatal(err)
	}
	for block, items := range endpoints {
		setType := objectType.AttributeTypes[block].(tftypes.Set)
		elementType := setType.ElementType.(tftypes.Object)
		var elements []tftypes.Value
		for _, item := range items {
			attrs := make(map[string]tftypes.Value, len(elementType.AttributeTypes))
			for name, attrType := range elementType.AttributeTypes {
				attrs[name] = tftypes.NewValue(attrType, nil)
			}
			attrs["name"] = tftypes.NewValue(tftypes.String, item.name)
			if item.level != nil {
				attrs["gzip_level"] = tftypes.NewValue(tftypes.Number, new(big.Float).SetInt64(*item.level))
			}
			elements = append(elements, tftypes.NewValue(elementType, attrs))
		}
		values[block] = tftypes.NewValue(setType, elements)
	}
	sourceState.Raw = tftypes.NewValue(objectType, values)
	resp := resource.MoveStateResponse{TargetState: newComputeAutoTargetState(ctx, t, r)}
	mover.StateMover(ctx, resource.MoveStateRequest{
		SourceProviderAddress: legacyFastlyProviderAddress,
		SourceSchemaVersion:   legacyServiceComputeSchemaV0,
		SourceState:           sourceState,
		SourceTypeName:        legacyServiceComputeTypeName,
	}, &resp)
	return resp
}

func TestMoveLegacyServiceComputeStateKeepsLoggingGzipHints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	endpoints := map[string][]legacyGzipEndpoint{}
	for _, block := range legacystate.LoggingGzipBlocks {
		endpoints[block] = legacyGzipEndpoints
	}
	resp := moveLegacyComputeLoggingGzip(t, endpoints)
	if len(resp.Diagnostics) != 0 {
		t.Fatalf("state mover returned diagnostics: %v", resp.Diagnostics)
	}
	wantOrder := []string{"codec", "default", "six", "zero"}
	wantLevel := map[string]int64{"codec": -1, "default": -1, "six": 6, "zero": 0}
	for _, block := range legacystate.LoggingGzipBlocks {
		var got []types.Object
		if diags := resp.TargetState.GetAttribute(ctx, path.Root(block), &got); diags.HasError() {
			t.Fatalf("GetAttribute(%s) returned diagnostics: %v", block, diags)
		}
		if len(got) != len(wantOrder) {
			t.Fatalf("%s: got %d hints, want %d", block, len(got), len(wantOrder))
		}
		for i, object := range got {
			attrs := object.Attributes()
			name := attrs["name"].(types.String).ValueString()
			if name != wantOrder[i] || attrs["gzip_level"].(types.Int64).ValueInt64() != wantLevel[name] {
				t.Errorf("%s[%d] = %s/%v, want %s/%d", block, i, name, attrs["gzip_level"], wantOrder[i], wantLevel[wantOrder[i]])
			}
			for attrName, value := range attrs {
				if attrName != "name" && attrName != "gzip_level" && !value.IsNull() {
					t.Errorf("%s.%s is %v, want null for Read to fill", block, attrName, value)
				}
			}
		}
	}

	// The first Read matches the API's endpoints against these hints. With no
	// hint, an explicit 0 would become -1 and an API-chosen level with a codec
	// would stay, and either would plan a service update.
	var state Model
	if diags := resp.TargetState.Get(ctx, &state); diags.HasError() {
		t.Fatalf("moved state does not decode: %v", diags)
	}
	remote := map[string]struct {
		codec string
		level int
	}{"zero": {"", 0}, "codec": {"zstd", 3}, "default": {"", 0}, "six": {"", 6}}
	check := func(block, name string, level int64) {
		if level != wantLevel[name] {
			t.Errorf("%s %s: first refresh gzip_level = %d, want %d", block, name, level, wantLevel[name])
		}
	}
	var ftps []loggingftp.ComputeNestedModel
	var sftps []loggingsftp.ComputeNestedModel
	var foses []loggingfos.ComputeNestedModel
	for name, api := range remote {
		ftps = append(ftps, loggingftp.FlattenToComputeNestedModel(&fastly.FTP{Name: new(name), CompressionCodec: new(api.codec), GzipLevel: new(api.level)}))
		sftps = append(sftps, loggingsftp.FlattenToComputeNestedModel(&fastly.SFTP{Name: new(name), CompressionCodec: new(api.codec), GzipLevel: new(api.level)}))
		foses = append(foses, loggingfos.FlattenToComputeNestedModel(&fastly.FOS{Name: new(name), CompressionCodec: new(api.codec), GzipLevel: new(api.level)}))
	}
	for _, m := range loggingftp.ComputeMatchOrder(ftps, state.LoggingFTP) {
		check("logging_ftp", m.Name.ValueString(), m.GzipLevel.ValueInt64())
	}
	for _, m := range loggingsftp.ComputeMatchOrder(sftps, state.LoggingSFTP) {
		check("logging_sftp", m.Name.ValueString(), m.GzipLevel.ValueInt64())
	}
	for _, m := range loggingfos.ComputeMatchOrder(foses, state.LoggingFOS) {
		check("logging_fos", m.Name.ValueString(), m.GzipLevel.ValueInt64())
	}
}

func TestMoveLegacyServiceComputeStateRejectsMalformedLoggingGzip(t *testing.T) {
	t.Parallel()
	for name, endpoints := range map[string][]legacyGzipEndpoint{
		"duplicate":     {{"same", gzipLevel(0)}, {"same", gzipLevel(1)}},
		"missing name":  {{"", gzipLevel(0)}},
		"invalid range": {{"high", gzipLevel(10)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resp := moveLegacyComputeLoggingGzip(t, map[string][]legacyGzipEndpoint{"logging_ftp": endpoints})
			if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics[0].Summary(), "logging_ftp") {
				t.Fatalf("malformed logging_ftp state accepted: %v", resp.Diagnostics)
			}
		})
	}
}

// loggingBlocksWithGzipLevel returns the logging blocks whose elements have a
// gzip_level, from a schema's full object type.
func loggingBlocksWithGzipLevel(t *testing.T, schemaType attr.Type) []string {
	t.Helper()
	object, ok := schemaType.(types.ObjectType)
	if !ok {
		t.Fatalf("schema type is %T, want an object", schemaType)
	}
	var blocks []string
	for name, attrType := range object.AttrTypes {
		if !strings.HasPrefix(name, "logging_") {
			continue
		}
		var element attr.Type
		switch collection := attrType.(type) {
		case types.ListType:
			element = collection.ElemType
		case types.SetType:
			element = collection.ElemType
		default:
			continue
		}
		if endpoint, ok := element.(types.ObjectType); ok {
			if _, ok := endpoint.AttrTypes["gzip_level"]; ok {
				blocks = append(blocks, name)
			}
		}
	}
	slices.Sort(blocks)
	return blocks
}

// LoggingGzipBlocks must name every logging block with a gzip_level in both
// the legacy source schema and the target schema, so a block that gains one
// cannot silently lose its hint.
func TestMoveLegacyServiceComputeStateGzipBlocksMatchSchemas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	want := slices.Sorted(slices.Values(legacystate.LoggingGzipBlocks))
	var schemaResp resource.SchemaResponse
	NewResource().(*Resource).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("Schema() returned diagnostics: %v", schemaResp.Diagnostics)
	}
	for label, schemaType := range map[string]attr.Type{
		"target": schemaResp.Schema.Type(),
		"legacy": legacyServiceComputeMoveStateSchema().Type(),
	} {
		if got := loggingBlocksWithGzipLevel(t, schemaType); !slices.Equal(got, want) {
			t.Errorf("%s logging blocks with gzip_level = %v, want legacystate.LoggingGzipBlocks %v", label, got, want)
		}
	}
}
