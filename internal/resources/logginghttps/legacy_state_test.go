package logginghttps

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The state mover leaves each endpoint's name and SDKv2 gzip_level in state;
// the first refresh must keep them instead of inferring a level from the API.
func TestLegacyHTTPSGzipHintsSurviveFirstRead(t *testing.T) {
	t.Parallel()
	hints := map[string]int64{"zero": 0, "codec": -1, "default": -1, "six": 6}
	var compute []ComputeNestedModel
	var vcl []NestedModel
	for name, level := range hints {
		hint := commonModel{Name: types.StringValue(name), GzipLevel: types.Int64Value(level)}
		compute = append(compute, ComputeNestedModel{commonModel: hint})
		vcl = append(vcl, NestedModel{commonModel: hint})
	}
	var remoteCompute []ComputeNestedModel
	var remoteVCL []NestedModel
	for _, item := range []struct {
		name, codec string
		level       int64
	}{
		{"zero", "", 0}, {"codec", "gzip", 3}, {"default", "", 0}, {"six", "", 6},
	} {
		remote := commonModel{
			Name: types.StringValue(item.name), CompressionCodec: types.StringValue(item.codec),
			GzipLevel: types.Int64Value(item.level),
		}
		remoteCompute = append(remoteCompute, ComputeNestedModel{commonModel: remote})
		remoteVCL = append(remoteVCL, NestedModel{commonModel: remote})
	}
	for _, model := range ComputeMatchOrder(remoteCompute, compute) {
		if model.GzipLevel.ValueInt64() != hints[model.Name.ValueString()] {
			t.Fatal("Compute HTTPS gzip hint lost on first refresh")
		}
	}
	for _, model := range MatchOrder(remoteVCL, vcl) {
		if model.GzipLevel.ValueInt64() != hints[model.Name.ValueString()] {
			t.Fatal("VCL HTTPS gzip hint lost on first refresh")
		}
	}
}
