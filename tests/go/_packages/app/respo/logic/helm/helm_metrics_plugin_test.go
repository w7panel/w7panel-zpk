package helm

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestMetricsPluginPacksYAMLWithoutChart(t *testing.T) {
	manifest := contractManifest()
	manifest.Application.Type = commonlogic.MetricsPluginApp
	manifest.Platform.Helm = commonlogic.Helm{
		DependYamls: []commonlogic.HelmDependYaml{{
			Name: "monitor.yaml",
			Yaml: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: monitor-config\ndata:\n  mode: yaml\n",
		}},
	}
	objects := renderContractChart(t, packContractChart(t, manifest), nil)
	configs := contractObjectsOfKind(objects, "ConfigMap")
	if len(configs) != 1 || configs[0].Object["data"].(map[string]interface{})["mode"] != "yaml" {
		t.Fatalf("monitoring YAML not rendered: %v", configs)
	}
	if len(contractObjectsOfKind(objects, "Deployment")) != 0 || len(contractObjectsOfKind(objects, "WasmPlugin")) != 0 {
		t.Fatal("YAML monitoring plugin generated native workload or gateway plugin")
	}
}

func TestMetricsPluginPacksUserChart(t *testing.T) {
	root := t.TempDir()
	chart := filepath.Join(root, "monitor")
	writeContractFile(t, filepath.Join(chart, "Chart.yaml"), "apiVersion: v2\nname: monitor\nversion: 1.0.0\n")
	writeContractFile(t, filepath.Join(chart, "values.yaml"), "retention: 7d\n")
	writeContractFile(t, filepath.Join(chart, "templates", "config.yaml"), "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: monitor-config\ndata:\n  retention: {{ .Values.retention | quote }}\n")
	archive := filepath.Join(root, "monitor.tgz")
	if err := function.ZipHelmChart(chart, archive); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()
	manifest := contractManifest()
	manifest.Application.Type = commonlogic.MetricsPluginApp
	manifest.Platform.Helm = commonlogic.Helm{
		ChartName: server.URL + "/monitor.tgz",
		Configs:   []interface{}{map[string]interface{}{"name": "retention", "value": "15d"}},
	}
	objects := renderContractChart(t, packContractChart(t, manifest), nil)
	configs := contractObjectsOfKind(objects, "ConfigMap")
	if len(configs) != 1 || configs[0].Object["data"].(map[string]interface{})["retention"] != "15d" {
		t.Fatalf("chart values not applied: %v", configs)
	}
	if len(contractObjectsOfKind(objects, "Deployment")) != 0 || len(contractObjectsOfKind(objects, "WasmPlugin")) != 0 {
		t.Fatal("monitoring plugin generated native workload or gateway plugin")
	}
}
