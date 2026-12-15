package servicecdnauto

import (
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestWholeNumber(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   types.Number
		want int64
		ok   bool
	}{
		{"null", types.NumberNull(), 0, false},
		{"unknown", types.NumberUnknown(), 0, false},
		{"zero", types.NumberValue(big.NewFloat(0)), 0, true},
		{"whole", types.NumberValue(big.NewFloat(7200)), 7200, true},
		{"max int32", types.NumberValue(big.NewFloat(2147483647)), 2147483647, true},
		{"above int32", types.NumberValue(big.NewFloat(2147483648)), 0, false},
		{"negative", types.NumberValue(big.NewFloat(-1)), 0, false},
		{"fractional", types.NumberValue(big.NewFloat(1.5)), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := wholeNumber(tc.in)
			if got != tc.want || ok != tc.ok {
				t.Errorf("wholeNumber() = %d, %v; want %d, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestLegacyServiceSettingsIgnoresUnusableValues(t *testing.T) {
	t.Parallel()
	_, ok := legacyServiceSettings(types.StringUnknown(), types.NumberUnknown(), types.BoolUnknown(), types.BoolNull(), types.NumberValue(big.NewFloat(-5)))
	if ok {
		t.Fatal("unknown, null and out-of-range values must fall back to defaults and omit the block")
	}
	got, ok := legacyServiceSettings(types.StringNull(), types.NumberNull(), types.BoolNull(), types.BoolNull(), types.NumberNull())
	if ok || got.DefaultTTL.ValueInt64() != 3600 {
		t.Fatalf("all-null settings = %+v, %v", got, ok)
	}
}
