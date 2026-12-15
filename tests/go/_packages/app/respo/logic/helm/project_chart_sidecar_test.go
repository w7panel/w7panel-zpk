package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	copy2 "github.com/otiai10/copy"
	"sigs.k8s.io/yaml"
)

func TestProjectChartSupportsSidecar(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	projectChartDir := filepath.Join(filepath.Dir(sourceFile), "..", "..", "..", "..", "charts")
	chartDir := filepath.Join(t.TempDir(), "zpk")
	if err := copy2.Copy(projectChartDir, chartDir); err != nil {
		t.Fatal(err)
	}

	// The two shared templates are supplied by the ZPK packager.
	pack := &HelmPack{}
	templates := filepath.Join(chartDir, "templates")
	if err := pack.generateSidecarHelpersTemplate(templates); err != nil {
		t.Fatal(err)
	}
	if err := pack.generateSidecarResourcesTemplate(templates); err != nil {
		t.Fatal(err)
	}
	sidecarDir := filepath.Join(chartDir, "charts", "fixture-sidecar")
	if err := os.MkdirAll(filepath.Join(sidecarDir, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	sidecarChart := `apiVersion: v2
name: fixture-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7.cc/sidecar-pod-annotations-template: fixture-sidecar.podAnnotations
  w7.cc/sidecar-host-aliases-template: fixture-sidecar.hostAliases
  w7.cc/sidecar-init-template: fixture-sidecar.initContainers
  w7.cc/sidecar-container-template: fixture-sidecar.containers
  w7.cc/sidecar-volumes-template: fixture-sidecar.volumes
  w7.cc/sidecar-resources-template: fixture-sidecar.resources
`
	if err := os.WriteFile(filepath.Join(sidecarDir, "Chart.yaml"), []byte(sidecarChart), 0644); err != nil {
		t.Fatal(err)
	}
	sidecarTemplates := `{{- define "fixture-sidecar.podAnnotations" -}}
sidecar.example/enabled: "true"
{{- end -}}
{{- define "fixture-sidecar.hostAliases" -}}
- ip: 127.0.0.2
  hostnames:
    - sidecar.internal
{{- end -}}
{{- define "fixture-sidecar.initContainers" -}}
- name: fixture-init
  image: busybox:1.36
{{- end -}}
{{- define "fixture-sidecar.containers" -}}
- name: fixture-sidecar
  image: busybox:1.36
  volumeMounts:
    - name: fixture-data
      mountPath: /fixture
{{- end -}}
{{- define "fixture-sidecar.volumes" -}}
- name: fixture-data
  emptyDir: {}
{{- end -}}
{{- define "fixture-sidecar.resources" -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: fixture-sidecar-resource
data:
  serviceAccountName: {{ .W7PanelArtifact.serviceAccountName | quote }}
{{- end -}}
`
	if err := os.WriteFile(filepath.Join(sidecarDir, "templates", "_sidecar.tpl"), []byte(sidecarTemplates), 0644); err != nil {
		t.Fatal(err)
	}

	chartPath := filepath.Join(chartDir, "Chart.yaml")
	chartContent, err := os.ReadFile(chartPath)
	if err != nil {
		t.Fatal(err)
	}
	chart := ChartYAML{}
	if err = yaml.Unmarshal(chartContent, &chart); err != nil {
		t.Fatal(err)
	}
	chart.Dependencies = append(chart.Dependencies, Dependency{
		Name:       "fixture-sidecar",
		Version:    "0.1.0",
		Repository: "file://./charts/fixture-sidecar",
	})
	if err = writeYAMLFile(chartPath, chart); err != nil {
		t.Fatal(err)
	}

	valuesPath := filepath.Join(chartDir, "values.yaml")
	valuesContent, err := os.ReadFile(valuesPath)
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]interface{})
	if err = yaml.Unmarshal(valuesContent, &values); err != nil {
		t.Fatal(err)
	}
	values["w7panelSidecars"] = []map[string]string{{"chart": "fixture-sidecar"}}
	if err = writeYAMLFile(valuesPath, values); err != nil {
		t.Fatal(err)
	}

	if err := migrateChartAnnotations(valuesPath, annotationTarget{Identify: "zpk", Custom: true, SidecarHost: true}); err != nil {
		t.Fatal(err)
	}
	rendered, err := exec.Command(
		"helm", "template", "zpk", chartDir,
		"--set", "global.DOMAIN=example.test",
		"--set", "global.REGISTRY_NATIVE_USERNAME=user",
		"--set", "global.REGISTRY_NATIVE_PASSWORD=pass",
		"--set", "global.WEBHOOK_TOKEN=token",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("render project chart with sidecar: %v\n%s", err, rendered)
	}
	for _, expected := range []string{
		"sidecar.example/enabled: \"true\"",
		"hostAliases:",
		"sidecar.internal",
		"initContainers:",
		"name: fixture-init",
		"name: fixture-sidecar",
		"name: fixture-data",
		"name: fixture-sidecar-resource",
		`serviceAccountName: "zpk"`,
	} {
		if !strings.Contains(string(rendered), expected) {
			t.Fatalf("rendered chart does not contain %q:\n%s", expected, rendered)
		}
	}
}
