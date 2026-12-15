package servicecdnauto

import (
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNonNegativeInt64(t *testing.T) {
	t.Parallel()
	huge, _ := new(big.Float).SetString("9223372036854775808")
	for _, tc := range []struct {
		name    string
		in      types.Number
		want    int64
		ok      bool
		wantErr bool
	}{
		{"null", types.NumberNull(), 0, false, false},
		{"unknown", types.NumberUnknown(), 0, false, false},
		{"zero", types.NumberValue(big.NewFloat(0)), 0, true, false},
		{"whole", types.NumberValue(big.NewFloat(7200)), 7200, true, false},
		{"max int32", types.NumberValue(big.NewFloat(2147483647)), 2147483647, true, false},
		{"above int32", types.NumberValue(big.NewFloat(2147483648)), 2147483648, true, false},
		{"negative", types.NumberValue(big.NewFloat(-1)), 0, false, true},
		{"fractional", types.NumberValue(big.NewFloat(1.5)), 0, false, true},
		{"above int64", types.NumberValue(huge), 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok, err := nonNegativeInt64("default_ttl", tc.in)
			if (err != nil) != tc.wantErr || got != tc.want || ok != tc.ok {
				t.Errorf("nonNegativeInt64() = %d, %v, %v; want %d, %v, error=%v", got, ok, err, tc.want, tc.ok, tc.wantErr)
			}
		})
	}
}

func TestLegacyServiceSettingsAbsentValuesUseDefaults(t *testing.T) {
	t.Parallel()
	got, ok, err := legacyServiceSettings(types.StringUnknown(), types.NumberUnknown(), types.BoolUnknown(), types.BoolNull(), types.NumberNull())
	if err != nil || ok || got.DefaultTTL.ValueInt64() != 3600 {
		t.Fatalf("absent settings = %+v, %v, %v", got, ok, err)
	}
}

func TestLegacyServiceSettingsRejectsUnrepresentableTTL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		ttl, staleTTL types.Number
	}{
		{"default_ttl", types.NumberValue(big.NewFloat(-5)), types.NumberNull()},
		{"stale_if_error_ttl", types.NumberNull(), types.NumberValue(big.NewFloat(1.5))},
	} {
		if _, _, err := legacyServiceSettings(types.StringNull(), tc.ttl, types.BoolNull(), types.BoolNull(), tc.staleTTL); err == nil {
			t.Errorf("%s: unrepresentable value was accepted", tc.name)
		}
	}
}
