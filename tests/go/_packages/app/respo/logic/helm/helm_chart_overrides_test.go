package helm

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestHelmConfigOverridesMergeTypedValuesAndSparseArrays(t *testing.T) {
	dir := t.TempDir()
	writeContractFile(t, filepath.Join(dir, "values.yaml"), `replicaCount: 2
service:
  port: 80
  enabled: true
items:
  - name: first
    enabled: true
  - name: second
    enabled: true
annotations:
  existing: keep
`)
	configs := []interface{}{
		map[string]interface{}{"name": "service.port", "value": "8080"},
		map[string]interface{}{"name": "service.enabled", "value": "false"},
		map[string]interface{}{"name": "items[1].enabled", "value": "false"},
		map[string]interface{}{"name": "items[2].name", "value": `"third"`},
		map[string]interface{}{"name": `annotations."example.com/key"`, "value": `"true"`},
		map[string]interface{}{"name": "matrix[0][1]", "value": "[1, 2]"},
		map[string]interface{}{"name": "optional", "value": "null"},
		map[string]interface{}{"name": "empty", "value": ""},
		map[string]interface{}{"name": "invalidYaml", "value": "[unterminated"},
		map[string]interface{}{"name": " ", "value": "ignored"},
		map[string]interface{}{"name": "missingValue"},
	}
	packer := &HelmPack{Manifest: commonlogic.Manifest{Platform: commonlogic.Platform{Helm: commonlogic.Helm{Configs: configs}}}}
	if err := packer.applyHelmConfigOverrides(dir); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]interface{}
	if err := yaml.Unmarshal(content, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"replicaCount": float64(2),
		"service":      map[string]interface{}{"port": float64(8080), "enabled": false},
		"items": []interface{}{
			map[string]interface{}{"name": "first", "enabled": true},
			map[string]interface{}{"name": "second", "enabled": false},
			map[string]interface{}{"name": "third"},
		},
		"annotations": map[string]interface{}{"existing": "keep", "example.com/key": "true"},
		"matrix":      []interface{}{[]interface{}{nil, []interface{}{float64(1), float64(2)}}},
		"optional":    nil, "empty": "", "invalidYaml": "[unterminated",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged values:\n%s\nwant %#v", content, want)
	}
}

func TestHelmConfigOverridesRejectInvalidInputWithoutWriting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config interface{}
	}{
		{"entry must be object", "bad"},
		{"name must be string", map[string]interface{}{"name": 1, "value": "x"}},
		{"value must be string", map[string]interface{}{"name": "port", "value": 80}},
		{"empty path segment", map[string]interface{}{"name": "service..port", "value": "80"}},
		{"unclosed quote", map[string]interface{}{"name": `annotations."bad`, "value": "x"}},
		{"non numeric index", map[string]interface{}{"name": "items[bad]", "value": "x"}},
		{"negative index", map[string]interface{}{"name": "items[-1]", "value": "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			original := "port: 8080\n"
			writeContractFile(t, filepath.Join(dir, "values.yaml"), original)
			packer := &HelmPack{Manifest: commonlogic.Manifest{Platform: commonlogic.Platform{Helm: commonlogic.Helm{Configs: []interface{}{tc.config}}}}}
			if err := packer.applyHelmConfigOverrides(dir); err == nil {
				t.Fatal("invalid override was silently accepted")
			}
			assertFileContent(t, filepath.Join(dir, "values.yaml"), []byte(original))
		})
	}
}

func TestPackRemoteUserChartPreservesDefaultsAndRendersOverrides(t *testing.T) {
	root := t.TempDir()
	chartDir := filepath.Join(root, "upstream")
	writeContractFile(t, filepath.Join(chartDir, "Chart.yaml"), "apiVersion: v2\nname: upstream\nversion: 1.2.3\n")
	writeContractFile(t, filepath.Join(chartDir, "values.yaml"), `service:
  port: 80
  name: original
affinity:
  podAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: topology.kubernetes.io/zone
        labelSelector:
          matchLabels:
            app: upstream-peer
  podAntiAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: kubernetes.io/hostname
        labelSelector:
          matchLabels:
            app: upstream
`)
	writeContractFile(t, filepath.Join(chartDir, "templates", "config.yaml"), `apiVersion: v1
kind: ConfigMap
metadata:
  name: upstream-settings
data:
  port: {{ .Values.service.port | quote }}
  service: {{ .Values.service.name | quote }}
`)
	archive := filepath.Join(root, "upstream.tgz")
	if err := function.ZipHelmChart(chartDir, archive); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upstream.tgz" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()
	manifest := contractManifest()
	manifest.Application.Type = commonlogic.HelmApp
	manifest.Platform.Helm = commonlogic.Helm{
		ChartName:   server.URL + "/upstream.tgz",
		Configs:     []interface{}{map[string]interface{}{"name": "service.port", "value": "9090"}},
		DependYamls: []commonlogic.HelmDependYaml{{Name: "extra.yaml", Yaml: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: extra\n"}},
	}
	outputRoot := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputRoot, true, ""); err != nil {
		t.Fatal(err)
	}
	outputDir := filepath.Join(outputRoot, manifest.Application.Identifie)
	originalValues, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	packedValues, err := os.ReadFile(filepath.Join(outputDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var original, packed map[string]interface{}
	if err := yaml.Unmarshal(originalValues, &original); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(packedValues, &packed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original["affinity"], packed["affinity"]) {
		t.Fatalf("author scheduling rules changed: %#v", packed["affinity"])
	}
	objects := renderContractChart(t, outputDir, nil)
	configs := contractObjectsOfKind(objects, "ConfigMap")
	if len(configs) != 2 {
		t.Fatalf("configmaps = %+v", configs)
	}
	found := false
	for _, object := range configs {
		if object.GetName() != "upstream-settings" {
			continue
		}
		data, _ := object.Object["data"].(map[string]interface{})
		if data["port"] != "9090" || data["service"] != "original" {
			t.Fatalf("overrides/defaults = %#v", data)
		}
		found = true
	}
	if !found {
		t.Fatal("user template missing")
	}
	if len(contractObjectsOfKind(objects, "Deployment")) != 0 {
		t.Fatal("user Helm branch also generated native workload")
	}
	if _, err := os.Stat(filepath.Join(outputDir, "upstream.tgz")); !os.IsNotExist(err) {
		t.Fatalf("temporary download remains: %v", err)
	}
}

func TestPackUserChartRejectsRemoteDownloadFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	manifest := contractManifest()
	manifest.Platform.Helm.ChartName = server.URL + "/missing.tgz"
	err := PackManifestToHelm(manifest, nil, t.TempDir(), false, "")
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("download failure = %v", err)
	}
}
