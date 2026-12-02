package formula

import "testing"

func TestIsFormulaPlugin(t *testing.T) {
	tests := []struct {
		formulaType string
		want        bool
	}{
		{formulaType: "gateway-plugin", want: true},
		{formulaType: "app-plugin", want: true},
		{formulaType: "tradition", want: false},
	}

	for _, test := range tests {
		if got := IsFormulaPlugin(test.formulaType); got != test.want {
			t.Fatalf("IsFormulaPlugin(%q) = %v, want %v", test.formulaType, got, test.want)
		}
	}
}
