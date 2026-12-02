package formula

import (
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestApplyChildManifestVersion(t *testing.T) {
	depot := &Depot{}
	root := &commonlogic.Manifest{
		Platform: commonlogic.Platform{Depends: []commonlogic.Depend{
			{Identifie: "local-child", Type: "in"},
			{Identifie: "imported-child", Type: "in", From: "https://zpk.example.com"},
		}},
	}
	tests := []struct {
		identifie string
		version   string
		want      string
	}{
		{identifie: "local-child", version: "old-local", want: "1.0.1"},
		{identifie: "imported-child", version: "1.1.0", want: "1.1.0"},
	}
	for _, tt := range tests {
		child := &commonlogic.Manifest{Application: commonlogic.Application{
			Identifie: tt.identifie,
			Version:   tt.version,
		}}
		depot.applyChildManifestVersion(root, child, "1.0.1")
		if child.Application.Version != tt.want {
			t.Fatalf("%s version = %q, want %q", tt.identifie, child.Application.Version, tt.want)
		}
	}
}
