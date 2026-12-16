package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestPluginInstallDoesNotProvisionTradition(t *testing.T) {
	packer := NewHelmPack(commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo-app", Type: commonlogic.PluginApp},
		Platform: commonlogic.Platform{Plugin: &commonlogic.Plugin{
			TraditionName: "paid-php", TraditionVersion: "8.3",
		}},
	}, nil, t.TempDir(), "0.1.0", false, "")
	chartDir := t.TempDir()
	if err := packer.generatePluginAppTemplates(chartDir); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(chartDir, "shell-job.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"tradition-shell", "provision:site", "create:site", "create_environment_app"} {
		if strings.Contains(string(content), forbidden) {
			t.Fatalf("traditional app must not provision environment: found %q", forbidden)
		}
	}
}
