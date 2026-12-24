package analyze

import (
	"testing"

	"github.com/zclconf/go-cty/cty"
)

func TestIntBetweenAcceptsNumericStrings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value cty.Value
		want  bool
	}{
		{cty.NumberIntVal(6), true},
		{cty.StringVal("6"), true},
		{cty.StringVal("0"), true},
		{cty.StringVal("10"), false},
		{cty.StringVal("6.5"), false},
		{cty.StringVal("six"), false},
		{cty.True, false},
		{cty.NullVal(cty.String), false},
	}
	for _, test := range tests {
		if got := intBetween(test.value, 0, 9); got != test.want {
			t.Errorf("intBetween(%#v, 0, 9) = %v, want %v", test.value, got, test.want)
		}
	}
}
