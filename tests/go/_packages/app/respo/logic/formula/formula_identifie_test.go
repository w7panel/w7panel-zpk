package formula

import "testing"

func TestValidateIdentifie(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "single word", value: "demo"},
		{name: "compound", value: "demo-app"},
		{name: "uppercase remains compatible", value: "Demo-App"},
		{name: "empty", value: "", wantErr: true},
		{name: "leading dash", value: "-demo", wantErr: true},
		{name: "trailing dash", value: "demo-", wantErr: true},
		{name: "duplicate dash", value: "demo--app", wantErr: true},
		{name: "whitespace", value: "demo app", wantErr: true},
		{name: "path separator", value: "demo/app", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateIdentifie(test.value)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateIdentifie(%q) error = %v, wantErr=%v", test.value, err, test.wantErr)
			}
		})
	}
}
