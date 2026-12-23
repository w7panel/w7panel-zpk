package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestWithMicroAppSubchartAddsIndependentChart(t *testing.T) {
	chartDir := t.TempDir()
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

	bindings := []logic2.Bindings{{
		Name: "founder", Title: "云服务", LoadMode: "iframe",
		Menu:          []logic2.Menu{{Title: "授权与续费", Do: "#/orders"}},
		BackendConfig: logic2.BackendConfig{Type: "external", BackendUrl: "https://market.example.com/"},
	}}
	options, err := resolveDynamicHelmPackageOptions(
		WithMicroAppSubchart("zpk-market", testMicroAppApplication(), bindings),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(options.transforms) != 1 {
		t.Fatalf("transforms = %d, want 1", len(options.transforms))
	}
	if err = options.transforms[0](chartDir); err != nil {
		t.Fatal(err)
	}

	assertFileContent(t, filepath.Join(chartDir, "values.yaml"), originalValues)
	assertFileContent(t, filepath.Join(templatesDir, "microapp.yaml"), originalTemplate)

	subchartDir := filepath.Join(chartDir, "charts", "zpk-market")
	valuesContent, err := os.ReadFile(filepath.Join(subchartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]interface{})
	if err = yaml.Unmarshal(valuesContent, &values); err != nil {
		t.Fatal(err)
	}
	menuValues := values["bindings"].([]interface{})
	backendValues := values["backend_config"].([]interface{})
	if len(menuValues) != 1 || menuValues[0].(map[string]interface{})["name"] != "founder" {
		t.Fatalf("bindings = %#v", menuValues)
	}
	if len(backendValues) != 1 || backendValues[0].(map[string]interface{})["role"] != "founder" {
		t.Fatalf("backend_config = %#v", backendValues)
	}
	templateContent, err := os.ReadFile(filepath.Join(subchartDir, "templates", "microapp.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`w7panel.com/identifie: "demo-app"`,
		`w7panel.com/version: "1.2.3"`,
		`w7panel.com/manifest-type: "native"`,
		`w7.cc/manifest-type: "native"`,
		`w7panel.com/group-name: {{ $group | quote }}`,
		`w7.cc/group-name: {{ $group | quote }}`,
		`title: "Demo App"`,
		`w7panel.com/order: "7"`,
	} {
		if !strings.Contains(string(templateContent), expected) {
			t.Fatalf("MicroApp template does not contain %q:\n%s", expected, templateContent)
		}
	}

	// 独立市场子 Chart 不能依赖宿主的 _helpers.tpl。
	apps := contractObjectsOfKind(renderContractChart(t, subchartDir, nil), "MicroApp")
	if len(apps) != 1 || apps[0].GetLabels()["w7panel.com/group-name"] != "isolated.contract" {
		t.Fatalf("independent MicroApp group: %v", apps)
	}
}

func TestWithMicroAppSubchartRejectsInvalidChartNames(t *testing.T) {
	for _, name := range []string{"", ".", "../market", "nested/market"} {
		t.Run(name, func(t *testing.T) {
			if _, err := resolveDynamicHelmPackageOptions(WithMicroAppSubchart(name, testMicroAppApplication(), nil)); err == nil {
				t.Fatalf("chart name %q was accepted", name)
			}
		})
	}
}

func TestWithPresentedMicroAppSubchartWritesPresentationMetadata(t *testing.T) {
	chartDir := t.TempDir()
	option := WithPresentedMicroAppSubchart(
		"market",
		testMicroAppApplication(),
		nil,
		MicroAppPresentation{Key: "zpk-market", Mode: MicroAppPresentationModeMultiple},
	)
	options, err := resolveDynamicHelmPackageOptions(option)
	if err != nil {
		t.Fatal(err)
	}
	if err = options.transforms[0](chartDir); err != nil {
		t.Fatal(err)
	}

	templateContent, err := os.ReadFile(filepath.Join(chartDir, "charts", "market", "templates", "microapp.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`w7panel.com/presentation-key: "zpk-market"`,
		`w7panel.com/presentation-mode: "multiple"`,
	} {
		if !strings.Contains(string(templateContent), expected) {
			t.Fatalf("MicroApp template does not contain %q:\n%s", expected, templateContent)
		}
	}
}

func TestWithPresentedMicroAppSubchartRejectsInvalidPresentation(t *testing.T) {
	tests := []MicroAppPresentation{
		{Mode: MicroAppPresentationModeMultiple},
		{Key: "invalid key", Mode: MicroAppPresentationModeMultiple},
		{Key: "zpk-market", Mode: "invalid"},
	}
	for _, presentation := range tests {
		if _, err := resolveDynamicHelmPackageOptions(WithPresentedMicroAppSubchart(
			"market",
			testMicroAppApplication(),
			nil,
			presentation,
		)); err == nil {
			t.Fatalf("presentation %#v was accepted", presentation)
		}
	}
}

func TestDynamicHelmCacheKeyTracksOptionAndBasePackage(t *testing.T) {
	helmPath := filepath.Join(t.TempDir(), "app.tgz")
	if err := os.WriteFile(helmPath, []byte("base-package-v1"), 0644); err != nil {
		t.Fatal(err)
	}
	application := testMicroAppApplication()
	options, err := resolveDynamicHelmPackageOptions(WithMicroAppSubchart("market", application, nil))
	if err != nil {
		t.Fatal(err)
	}
	firstKey, err := dynamicHelmCacheKey(helmPath, options.cacheParts)
	if err != nil {
		t.Fatal(err)
	}
	application.Annotation = map[string]interface{}{"unrelated": "changed"}
	sameOptions, err := resolveDynamicHelmPackageOptions(WithMicroAppSubchart("market", application, nil))
	if err != nil {
		t.Fatal(err)
	}
	sameKey, err := dynamicHelmCacheKey(helmPath, sameOptions.cacheParts)
	if err != nil {
		t.Fatal(err)
	}
	if firstKey != sameKey {
		t.Fatalf("unrelated annotation changed cache key: %s != %s", firstKey, sameKey)
	}

	changedOptions, err := resolveDynamicHelmPackageOptions(WithMicroAppSubchart("other-market", application, nil))
	if err != nil {
		t.Fatal(err)
	}
	changedKey, err := dynamicHelmCacheKey(helmPath, changedOptions.cacheParts)
	if err != nil {
		t.Fatal(err)
	}
	if firstKey == changedKey {
		t.Fatal("chart-name change must invalidate the cache")
	}
	presentedOptions, err := resolveDynamicHelmPackageOptions(WithPresentedMicroAppSubchart(
		"market",
		application,
		nil,
		MicroAppPresentation{Key: "zpk-market", Mode: MicroAppPresentationModeMultiple},
	))
	if err != nil {
		t.Fatal(err)
	}
	presentedKey, err := dynamicHelmCacheKey(helmPath, presentedOptions.cacheParts)
	if err != nil {
		t.Fatal(err)
	}
	if firstKey == presentedKey {
		t.Fatal("presentation change must invalidate the cache")
	}

	if err = os.WriteFile(helmPath, []byte("base-package-v2-with-different-size"), 0644); err != nil {
		t.Fatal(err)
	}
	packageKey, err := dynamicHelmCacheKey(helmPath, options.cacheParts)
	if err != nil {
		t.Fatal(err)
	}
	if firstKey == packageKey {
		t.Fatal("base package change must invalidate the cache")
	}
}

func TestBuildDynamicHelmPackageCleansBuildFiles(t *testing.T) {
	rootDir := t.TempDir()
	chartDir := filepath.Join(rootDir, "demo")
	if err := os.MkdirAll(chartDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 0.1.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	helmPath := filepath.Join(rootDir, "demo.tgz")
	if err := function.ZipHelmChart(chartDir, helmPath); err != nil {
		t.Fatal(err)
	}
	dynamicPath, err := BuildDynamicHelmPackage(
		helmPath,
		WithMicroAppSubchart("market", testMicroAppApplication(), nil),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !function.FileExists(dynamicPath) {
		t.Fatal("dynamic Helm package was not created")
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".build-") {
			t.Fatalf("temporary build directory was not cleaned: %s", entry.Name())
		}
	}
}

func testMicroAppApplication() logic2.Application {
	return logic2.Application{
		Name:      "Demo App",
		Identifie: "demo-app",
		Type:      logic2.Docker_App,
		Version:   "1.2.3",
		Order:     7,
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
