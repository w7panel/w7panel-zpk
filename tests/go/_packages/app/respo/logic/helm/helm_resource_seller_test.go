package helm

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestResourceSellerMenuPreservesExistingMenusAndHasFixedSource(t *testing.T) {
	manifest := contractManifest()
	manifest.Bindings = []commonlogic.Bindings{{Name: "founder", Support: "thirdparty_cd", Menu: []commonlogic.Menu{{Title: "控制台", Do: "#/console"}}}}
	chart := packContractChart(t, manifest)
	original, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	source := "https://registry.example/zpk/info/demo_app"
	archive := filepath.Join(t.TempDir(), "base.tgz")
	if err := function.ZipHelmChart(chart, archive); err != nil {
		t.Fatal(err)
	}
	base, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	dynamic, err := BuildDynamicHelmPackage(archive, BuildResourceSellerHelmOptions(manifest.Application, source)...)
	if err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, archive, base)
	cached, err := BuildDynamicHelmPackage(archive, BuildResourceSellerHelmOptions(manifest.Application, source)...)
	if err != nil || cached != dynamic {
		t.Fatalf("cache = %q, %v", cached, err)
	}
	changed, err := BuildDynamicHelmPackage(archive, BuildResourceSellerHelmOptions(manifest.Application, source+"-other")...)
	if err != nil || changed == dynamic {
		t.Fatalf("changed source cache = %q, %v", changed, err)
	}
	assertFileContent(t, filepath.Join(chart, "values.yaml"), original)
	apps := contractObjectsOfKind(renderContractChart(t, dynamic, nil), "MicroApp")
	if len(apps) != 2 {
		t.Fatalf("MicroApps = %d", len(apps))
	}
	var found bool
	for _, app := range apps {
		if app.GetLabels()["addon.w7panel.com/presentation-key"] != resourceSellerChartName {
			continue
		}
		found = true
		bindings, _, err := unstructured.NestedSlice(app.Object, "spec", "bindings")
		if err != nil || len(bindings) != 1 {
			t.Fatal(bindings, err)
		}
		binding := bindings[0].(map[string]interface{})
		if binding["name"] != "founder" {
			t.Fatal(binding)
		}
		menus := binding["menu"].([]interface{})
		if len(menus) != 1 {
			t.Fatal(menus)
		}
		menu := menus[0].(map[string]interface{})
		if menu["title"] != "资源售卖" || menu["is_default"] != int64(0) {
			t.Fatal(menu)
		}
		route := menu["do"].(string)
		target, page, hasFragment := strings.Cut(route, "#")
		if !hasFragment || target != "app:w7panel-seller?namespace=default" || !strings.HasPrefix(page, "/artifact-config?") {
			t.Fatal(route)
		}
		query, err := url.ParseQuery(strings.TrimPrefix(page, "/artifact-config?"))
		if err != nil {
			t.Fatal(err)
		}
		if len(query) != 2 || query.Get("artifactURL") != source || query.Get("title") != manifest.Application.Name {
			t.Fatal(query)
		}
	}
	if !found {
		t.Fatal("selling menu missing")
	}
}

func TestResourceSellerMenuSupportsAppsWithoutFrontendAndSkipsSeller(t *testing.T) {
	for _, identifie := range []string{"plain-app", "seller", "w7panel-seller", "w7panel_seller"} {
		manifest := contractManifest()
		manifest.Application.Identifie = identifie
		chart := packContractChart(t, manifest)
		options := BuildResourceSellerHelmOptions(manifest.Application, "https://registry.example/zpk/info/plain-app")
		resolved, err := resolveDynamicHelmPackageOptions(options...)
		if err != nil {
			t.Fatal(err)
		}
		for _, transform := range resolved.transforms {
			if err := transform(chart); err != nil {
				t.Fatal(err)
			}
		}
		apps := contractObjectsOfKind(renderContractChart(t, chart, nil), "MicroApp")
		expected := 1
		if identifie == "w7panel-seller" {
			expected = 0
		}
		if len(apps) != expected {
			t.Fatalf("%s apps=%d", identifie, len(apps))
		}
	}
}

func TestLibraryChartSkipsDynamicMenusWhenEmbedded(t *testing.T) {
	work := t.TempDir()
	lib := filepath.Join(work, "helper")
	if err := os.MkdirAll(filepath.Join(lib, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := writeYAMLFile(filepath.Join(lib, "Chart.yaml"), ChartYAML{
		APIVersion: "v2", Name: "helper", Version: "1.0.0", Type: "library",
	}); err != nil {
		t.Fatal(err)
	}
	const helper = `{{ define "helper.name" }}demo{{ end }}`
	if err := os.WriteFile(filepath.Join(lib, "templates", "_helper.tpl"), []byte(helper), 0644); err != nil {
		t.Fatal(err)
	}
	build := func(dir, name string) string {
		t.Helper()
		app := commonlogic.Application{Identifie: name, Type: commonlogic.HelmApp, Version: "1.0.0"}
		options := BuildResourceSellerHelmOptions(app, "https://repo.example/"+name)
		options = append(options, WithPresentedMicroAppSubchart("zpk-market", app, nil,
			MicroAppPresentation{Key: "zpk-market", Mode: MicroAppPresentationModeSingleton}))
		archive := filepath.Join(work, name+".tgz")
		if err := function.ZipHelmChart(dir, archive); err != nil {
			t.Fatal(err)
		}
		pkg, err := BuildDynamicHelmPackage(archive, options...)
		if err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	host := packContractChart(t, contractManifest())
	dep := filepath.Join(host, "charts", "helper")
	if err := function.UnzipHelmPackage(build(lib, "helper"), dep); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(dep, "templates", "_helper.tpl"), []byte(helper))
	for _, name := range []string{resourceSellerChartName, "zpk-market"} {
		if _, err := os.Stat(filepath.Join(dep, "charts", name)); !os.IsNotExist(err) {
			t.Errorf("library contains unexpected menu %s: %v", name, err)
		}
	}
	apps := contractObjectsOfKind(renderContractChart(t, build(host, "contract-app"), nil), "MicroApp")
	counts := map[string]int{}
	for _, app := range apps {
		counts[app.GetLabels()["addon.w7panel.com/presentation-key"]]++
	}
	if len(apps) != 2 || counts[resourceSellerChartName] != 1 || counts["zpk-market"] != 1 {
		t.Fatalf("expected one of each menu on the host, got %v", counts)
	}
}
