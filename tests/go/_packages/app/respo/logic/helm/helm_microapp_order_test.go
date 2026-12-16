package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestPackManifestToHelmUsesApplicationOrderForMicroApps(t *testing.T) {
	manifestWithFrontend := func(name string, order int) *commonlogic.Manifest {
		return &commonlogic.Manifest{
			Application: commonlogic.Application{Name: name, Identifie: name, Order: order},
			Web:         commonlogic.Source{Url: "https://example.invalid/" + name + ".zip"},
		}
	}

	parent := *manifestWithFrontend("parent", 0)
	parent.Platform.Depends = []commonlogic.Depend{
		{Identifie: "child-b"},
		{Identifie: "child-a"},
	}
	children := []*commonlogic.Manifest{
		manifestWithFrontend("child-a", 2),
		manifestWithFrontend("child-b", 1),
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(parent, children, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	orders := map[string]string{
		"parent":  "0",
		"child-b": "1",
		"child-a": "2",
	}
	for name, order := range orders {
		templatePath := filepath.Join(outputDir, "parent", "templates", "microapp.yaml")
		if name != "parent" {
			templatePath = filepath.Join(outputDir, "parent", "charts", name, "templates", "microapp.yaml")
		}
		content, err := os.ReadFile(templatePath)
		if err != nil {
			t.Fatalf("read %s: %v", templatePath, err)
		}
		if want := `w7panel.com/order: "` + order + `"`; !strings.Contains(string(content), want) {
			t.Fatalf("%s does not contain %q:\n%s", name, want, content)
		}
	}
}

func TestWriteMicroAppSubchartKeepsZeroApplicationOrder(t *testing.T) {
	chartDir := t.TempDir()
	application := commonlogic.Application{
		Name:      "child",
		Identifie: "child",
		Order:     0,
	}

	if err := writeMicroAppSubchart(chartDir, "child", application, nil, MicroAppPresentation{}); err != nil {
		t.Fatalf("writeMicroAppSubchart() error = %v", err)
	}

	templatePath := filepath.Join(chartDir, "charts", "child", "templates", "microapp.yaml")
	content, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatalf("read %s: %v", templatePath, err)
	}
	if want := `w7panel.com/order: "0"`; !strings.Contains(string(content), want) {
		t.Fatalf("microapp template does not contain %q:\n%s", want, content)
	}
}
