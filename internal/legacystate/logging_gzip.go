package legacystate

import (
	"context"
	"fmt"
	"math/big"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// LoggingGzipBlocks are the logging blocks that use a gzip_level of -1 for
// "not configured". The API reports a concrete level instead, so without a
// prior value the first refresh cannot tell an explicit 0 from unset, and a
// codec can make the API pick its own level.
var LoggingGzipBlocks = []string{
	"logging_blobstorage", "logging_cloudfiles", "logging_digitalocean", "logging_fos", "logging_ftp",
	"logging_gcs", "logging_https", "logging_openstack", "logging_s3", "logging_sftp",
}

const unsetGzipLevel = -1

// MoveLoggingGzipHints copies each endpoint's name and SDKv2 gzip_level for
// LoggingGzipBlocks into the target state, leaving every other attribute null
// for the first Read to fill from the API.
func MoveLoggingGzipHints(ctx context.Context, source *tfsdk.State, target *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, block := range LoggingGzipBlocks {
		var legacy types.Set
		diags.Append(source.GetAttribute(ctx, path.Root(block), &legacy)...)
		if diags.HasError() {
			return diags
		}
		hints, ok := loggingGzipHints(legacy)
		if !ok {
			diags.AddError(fmt.Sprintf("Unsupported legacy %s state", block),
				fmt.Sprintf("The legacy %s state contains a malformed, unknown or duplicate endpoint name or gzip level. Refresh with the legacy provider before retrying migration.", block))
			return diags
		}
		if len(hints) == 0 {
			continue
		}
		value, err := loggingGzipHintList(ctx, target, block, hints)
		if err != nil {
			diags.AddError(fmt.Sprintf("Unable to migrate legacy %s state", block), err.Error())
			return diags
		}
		diags.Append(target.SetAttribute(ctx, path.Root(block), value)...)
		if diags.HasError() {
			return diags
		}
	}
	return diags
}

type loggingGzipHint struct {
	name  string
	level int64
}

func loggingGzipHints(source types.Set) ([]loggingGzipHint, bool) {
	if source.IsNull() {
		return nil, true
	}
	if source.IsUnknown() {
		return nil, false
	}
	var hints []loggingGzipHint
	names := make(map[string]bool)
	for _, value := range source.Elements() {
		object, ok := value.(types.Object)
		if !ok || object.IsNull() || object.IsUnknown() {
			return nil, false
		}
		attrs := object.Attributes()
		name, ok := attrs["name"].(types.String)
		gzip, valid := attrs["gzip_level"].(types.Number)
		if !ok || name.IsNull() || name.IsUnknown() || name.ValueString() == "" ||
			names[name.ValueString()] || !valid || gzip.IsUnknown() {
			return nil, false
		}
		level := int64(unsetGzipLevel)
		if !gzip.IsNull() {
			var accuracy big.Accuracy
			level, accuracy = gzip.ValueBigFloat().Int64()
			if accuracy != big.Exact || level < unsetGzipLevel || level > 9 {
				return nil, false
			}
		}
		names[name.ValueString()] = true
		hints = append(hints, loggingGzipHint{name: name.ValueString(), level: level})
	}
	sort.Slice(hints, func(i, j int) bool { return hints[i].name < hints[j].name })
	return hints, true
}

// loggingGzipHintList builds the target list from the target schema's own
// element type, so every endpoint model gets correctly typed null attributes.
func loggingGzipHintList(ctx context.Context, target *tfsdk.State, block string, hints []loggingGzipHint) (types.List, error) {
	listType, diags := target.Schema.TypeAtPath(ctx, path.Root(block))
	if diags.HasError() {
		return types.List{}, fmt.Errorf("target schema has no %s list", block)
	}
	list, ok := listType.(types.ListType)
	if !ok {
		return types.List{}, fmt.Errorf("target %s is not a list", block)
	}
	element, ok := list.ElemType.(types.ObjectType)
	if !ok || element.AttrTypes["name"] != types.StringType || element.AttrTypes["gzip_level"] != types.Int64Type {
		return types.List{}, fmt.Errorf("target %s elements have no string name and integer gzip_level", block)
	}
	objects := make([]attr.Value, 0, len(hints))
	for _, hint := range hints {
		values := make(map[string]attr.Value, len(element.AttrTypes))
		for name, attrType := range element.AttrTypes {
			null, err := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), nil))
			if err != nil {
				return types.List{}, fmt.Errorf("target %s.%s has no null value: %w", block, name, err)
			}
			values[name] = null
		}
		values["name"] = types.StringValue(hint.name)
		values["gzip_level"] = types.Int64Value(hint.level)
		object, objectDiags := types.ObjectValue(element.AttrTypes, values)
		if objectDiags.HasError() {
			return types.List{}, fmt.Errorf("cannot build %s hint for %q", block, hint.name)
		}
		objects = append(objects, object)
	}
	value, listDiags := types.ListValue(element, objects)
	if listDiags.HasError() {
		return types.List{}, fmt.Errorf("cannot build %s hint list", block)
	}
	return value, nil
}
