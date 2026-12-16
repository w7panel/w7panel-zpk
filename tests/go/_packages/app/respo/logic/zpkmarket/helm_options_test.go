package zpkmarket

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/app/respo/logic/helm"
	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestBuildHelmOptionsAddsIndependentMarketSubchart(t *testing.T) {
	rootDir := t.TempDir()
	chartDir := filepath.Join(rootDir, "demo")
	templatesDir := filepath.Join(chartDir, "templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 0.1.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	originalValues := []byte("existing: true\n")
	originalTemplate := []byte("kind: ConfigMap\n")
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), originalValues, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templatesDir, "microapp.yaml"), originalTemplate, 0644); err != nil {
		t.Fatal(err)
	}
	basePackage := filepath.Join(rootDir, "demo.tgz")
	if err := function.ZipHelmChart(chartDir, basePackage); err != nil {
		t.Fatal(err)
	}

	application := commonlogic.Application{
		Name: "Demo App", Identifie: "demo-app", Type: commonlogic.Docker_App, Version: "1.2.3",
	}
	options := BuildHelmOptions(application, "https://market.example.com", 12, "ORDER-12")
	if len(options) != 1 {
		t.Fatalf("options = %d, want 1", len(options))
	}
	dynamicPackage, err := helm.BuildDynamicHelmPackage(basePackage, options...)
	if err != nil {
		t.Fatal(err)
	}
	extractedDir := filepath.Join(rootDir, "extracted")
	if err = function.UnzipHelmPackage(dynamicPackage, extractedDir); err != nil {
		t.Fatal(err)
	}

	assertFileContent(t, filepath.Join(extractedDir, "values.yaml"), originalValues)
	assertFileContent(t, filepath.Join(extractedDir, "templates", "microapp.yaml"), originalTemplate)

	marketDir := filepath.Join(extractedDir, "charts", microAppChartName)
	valuesContent, err := os.ReadFile(filepath.Join(marketDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]interface{})
	if err = yaml.Unmarshal(valuesContent, &values); err != nil {
		t.Fatal(err)
	}
	bindings := values["bindings"].([]interface{})
	backendConfigs := values["backend_config"].([]interface{})
	if len(bindings) != 1 || bindings[0].(map[string]interface{})["name"] != "founder" {
		t.Fatalf("market bindings = %#v", bindings)
	}
	if len(backendConfigs) != 1 || backendConfigs[0].(map[string]interface{})["backend_url"] != "https://market.example.com/" {
		t.Fatalf("market backend_config = %#v", backendConfigs)
	}

	templateContent, err := os.ReadFile(filepath.Join(marketDir, "templates", "microapp.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`w7panel.com/identifie: "demo-app"`,
		`title: "云服务"`,
		`w7panel.com/order: "9999"`,
		`w7panel.com/presentation-key: "zpk-market"`,
		`w7panel.com/presentation-mode: "singleton"`,
		"order_sn=ORDER-12",
	} {
		if !strings.Contains(string(templateContent), expected) && !strings.Contains(string(valuesContent), expected) {
			t.Fatalf("market subchart does not contain %q", expected)
		}
	}
}

func TestBuildHelmOptionsReturnsNilWithoutOrderSource(t *testing.T) {
	application := commonlogic.Application{Identifie: "demo-app"}
	for _, input := range []struct {
		goodsID int32
		orderSN string
	}{{orderSN: "ORDER-1"}, {goodsID: 12}} {
		if options := BuildHelmOptions(application, "https://market.example.com", input.goodsID, input.orderSN); options != nil {
			t.Fatalf("BuildHelmOptions(%d, %q) = %#v, want nil", input.goodsID, input.orderSN, options)
		}
	}
}

func TestBuildHelmOptionsIncludesPluginApp(t *testing.T) {
	application := commonlogic.Application{
		Identifie: "demo-plugin",
		Type:      commonlogic.PluginApp,
	}
	if options := BuildHelmOptions(application, "https://market.example.com", 12, "ORDER-12"); len(options) != 1 {
		t.Fatalf("BuildHelmOptions() options = %d, want 1", len(options))
	}
}

func assertFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s changed:\n%s", path, got)
	}
}
