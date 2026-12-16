package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestGenerateRegisterSiteTemplateUsesArtifactName(t *testing.T) {
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:         "演示制品",
			Identifie:    "demo-app",
			RegisterSite: true,
		},
	}
	outputDir := t.TempDir()

	packer := NewHelmPack(manifest, nil, outputDir, "0.1.0", false, "")
	if err := packer.generateRegisterSiteJobTemplate(outputDir, manifest); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join(outputDir, "site-register-site.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(content), "apiVersion: w7panel.w7.com/v1alpha1\n") != 2 {
		t.Fatalf("Site and its AppGroup target must use the panel API group:\n%s", content)
	}
	if !strings.Contains(string(content), `siteName: "演示制品"`) {
		t.Fatalf("site register template does not use artifact name:\n%s", content)
	}
}
