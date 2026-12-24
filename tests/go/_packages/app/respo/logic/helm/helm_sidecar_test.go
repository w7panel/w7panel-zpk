package helm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestRegisteredSiteRequiresCloudNoAuthSidecar(t *testing.T) {
	if got := requiredSidecarInfoURLs(commonlogic.Application{}); len(got) != 0 {
		t.Fatalf("non-site sidecars = %#v", got)
	}
	got := requiredSidecarInfoURLs(commonlogic.Application{RegisterSite: true})
	if len(got) != 1 || got[0].InfoURL != "https://zpk.w7.cc/zpk/respo/info/w7panel-cloudnoauth" || got[0].Chart != "w7panel-cloudnoauth" {
		t.Fatalf("registered-site sidecars = %#v", got)
	}
}

func TestDownloadRemoteSidecarChart(t *testing.T) {
	chartSource := filepath.Join(t.TempDir(), "remote-sidecar")
	if err := os.MkdirAll(chartSource, 0o755); err != nil {
		t.Fatal(err)
	}
	chartYAML := `apiVersion: v2
name: remote-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7panel.com/sidecar-container-template: remote-sidecar.container
`
	if err := os.WriteFile(filepath.Join(chartSource, "Chart.yaml"), []byte(chartYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "remote-sidecar.tgz")
	if err := function.ZipHelmChart(chartSource, archivePath); err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info/remote-sidecar":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"code":200,"data":{"helm_url":%q}}`, server.URL+"/download/remote-sidecar.tgz")
		case "/download/remote-sidecar.tgz":
			http.ServeFile(w, r, archivePath)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	chartDir, err := downloadRemoteHelmChart(t.Context(), server.URL+"/info/remote-sidecar", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(chartDir, "Chart.yaml")); err != nil {
		t.Fatalf("downloaded sidecar Chart.yaml is missing: %v", err)
	}
}

func TestSidecarResourcesTemplateIsAlwaysIncluded(t *testing.T) {
	outputDir := t.TempDir()
	packer := &HelmPack{}
	if err := packer.generateSidecarResourcesTemplate(outputDir); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(outputDir, "w7panel-sidecar-resources.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "w7panel.sidecars.uniqueResources") {
		t.Fatalf("unexpected resources template: %s", content)
	}
}

func TestHelmPackageAlwaysInjectsSidecarTemplates(t *testing.T) {
	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Helm Demo",
			Identifie: "helm-demo",
			Type:      commonlogic.HelmApp,
		},
		Platform: commonlogic.Platform{
			Helm: commonlogic.Helm{
				DependYamls: []commonlogic.HelmDependYaml{{
					Name: "deployment.yaml",
					Yaml: "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: helm-demo\n",
				}},
			},
		},
	}

	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}

	templatesDir := filepath.Join(outputDir, "helm-demo", "templates")
	tests := map[string]string{
		"_w7panel-sidecars.tpl":          `define "w7panel.podAnnotations"`,
		"w7panel-sidecar-resources.yaml": `include "w7panel.sidecars.uniqueResources"`,
	}
	for name, expected := range tests {
		content, err := os.ReadFile(filepath.Join(templatesDir, name))
		if err != nil {
			t.Fatalf("read injected Helm template %s: %v", name, err)
		}
		if !strings.Contains(string(content), expected) {
			t.Fatalf("injected Helm template %s does not contain %q", name, expected)
		}
	}
}

func TestConfigureHelmSidecarHost(t *testing.T) {
	chartDir := t.TempDir()
	writeTestFile := func(name, content string) {
		t.Helper()
		path := filepath.Join(chartDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile("Chart.yaml", `apiVersion: v2
name: host
version: 0.1.0
`)
	writeTestFile("values.yaml", "service:\n  port: 80\n")
	packer := &HelmPack{Sidecars: []HelmSidecar{{Chart: "fixture-sidecar"}}}
	if err := packer.configureHelmSidecarHost(chartDir); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]interface{}{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	configured, ok := values["w7panelSidecars"].([]interface{})
	if !ok || len(configured) != 1 {
		t.Fatalf("w7panelSidecars = %#v", values["w7panelSidecars"])
	}
	configuredSidecar, ok := configured[0].(map[string]interface{})
	if !ok || len(configuredSidecar) != 1 || configuredSidecar["chart"] != "fixture-sidecar" {
		t.Fatalf("w7panelSidecars entry = %#v", configured[0])
	}
}

func TestAllGeneratedJobTemplatesIncludeNativeSidecarContract(t *testing.T) {
	tests := map[string][]string{
		"shell-job.yaml.tpl": {"w7panel.sidecars.jobInitContainers", "w7panel.sidecars.jobVolumes"},
	}
	for name, expectedValues := range tests {
		t.Run(name, func(t *testing.T) {
			content, err := loadHelmTemplate(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, expected := range expectedValues {
				if !strings.Contains(content, expected) {
					t.Fatalf("%s does not contain %q", name, expected)
				}
			}
			if strings.HasPrefix(name, "tradition-") && strings.Contains(content, "\n      initContainers:") {
				t.Fatalf("%s still injects sidecars into the outer orchestration Job", name)
			}
		})
	}
}

func TestGeneratedWorkloadAndJobRenderSidecarContracts(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{Name: "Demo", Identifie: "demo", Type: commonlogic.Docker_App},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Name: "Demo", Identifie: "demo"},
			Workload: commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{
				Name:  "demo",
				Image: "example.invalid/demo:latest",
				Ports: []corev1.ContainerPort{{ContainerPort: 8080}},
			}},
			Shells: []commonlogic.Shell{{Title: "migrate", Type: "post-install", Shell: "true", Container: "demo"}},
		},
	}
	packer := NewHelmPack(manifest, nil, outputDir, "0.1.0", false, "")
	packer.Sidecars = []HelmSidecar{{Chart: "fixture-sidecar"}}

	dependencyDir := filepath.Join(outputDir, "demo", "charts", "fixture-sidecar")
	if err := os.MkdirAll(filepath.Join(dependencyDir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dependencyDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile("Chart.yaml", `apiVersion: v2
name: fixture-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7panel.com/sidecar-host-aliases-template: fixture.hostAliases
  w7panel.com/sidecar-init-template: fixture.init
  w7panel.com/sidecar-container-template: fixture.container
  w7panel.com/sidecar-job-container-template: fixture.jobContainer
  w7panel.com/sidecar-volumes-template: fixture.volumes
  w7panel.com/sidecar-resources-template: fixture.resources
`)
	writeTestFile("values.yaml", "{}\n")
	writeTestFile("templates/_sidecar.tpl", `{{- define "fixture.init" -}}
- name: fixture-iptables
  image: fixture:latest
{{- end -}}
{{- define "fixture.hostAliases" -}}
- ip: 198.18.0.1
  hostnames: [api.w7.cc]
{{- end -}}
{{- define "fixture.container" -}}
- name: fixture-sidecar
  image: fixture:latest
{{- end -}}
{{- define "fixture.jobContainer" -}}
- name: fixture-sidecar
  image: fixture:latest
  restartPolicy: Always
{{- end -}}
{{- define "fixture.volumes" -}}
- name: fixture-volume
  emptyDir: {}
{{- end -}}
{{- define "fixture.resources" -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: fixture-sidecar-config
{{- end -}}
`)

	if err := packer.PackToHelm(); err != nil {
		t.Fatal(err)
	}
	rendered, err := exec.Command("helm", "template", "--debug", "demo", filepath.Join(outputDir, "demo")).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	content := string(rendered)
	for _, expected := range []string{"name: fixture-iptables", "name: fixture-sidecar", "restartPolicy: Always", "name: fixture-volume", "name: fixture-sidecar-config", "ip: 198.18.0.1", "api.w7.cc"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("rendered chart does not contain %q:\n%s", expected, content)
		}
	}
}

func TestTraditionJobsRenderSidecarsIntoRuntimeTargets(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	chartDir := filepath.Join(t.TempDir(), "demo")
	dependencyDir := filepath.Join(chartDir, "charts", "fixture-sidecar")
	if err := os.MkdirAll(filepath.Join(dependencyDir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(filepath.Join(chartDir, "Chart.yaml"), `apiVersion: v2
name: demo
type: application
version: 0.1.0
dependencies:
  - name: fixture-sidecar
    version: 0.1.0
    repository: file://charts/fixture-sidecar
`)
	writeTestFile(filepath.Join(chartDir, "values.yaml"), `annotations:
  app.w7panel.com/inject-root-ca: "true"
podAnnotations: {}
w7panelSidecars:
  - chart: fixture-sidecar
global:
  panel:
    innerUrl: http://panel
    panelRealToken: token
    panelAccessToken: access-token
plugin:
  artifactIdentifie: demo
  traditionIdentifie: php
  siteRoot: /workspace/site
  pvcName: w7-sitemanager-site-manager
  volumeName: tradition-site
ingressForceHttps: false
ingress:
  root:
    enabled: true
    hosts:
      - host: demo.example.test
service:
  type: ClusterIP
  ports: []
serviceAccount:
  create: false
  name: default
jobs:
  - name: sidecar-contract
    title: sidecar contract
    type: post-install
    weight: 0
    image: busybox:stable
    shell: "true"
    container:
      image:
        repository: busybox
        tag: stable
        pullPolicy: IfNotPresent
      env: []
      resources: {}
      volumeMounts: []
job:
  affinity: {}
  preferredAffinity: {}
volumes: []
startParams: {}
`)
	writeTestFile(filepath.Join(dependencyDir, "Chart.yaml"), `apiVersion: v2
name: fixture-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7panel.com/sidecar-init-template: fixture.init
  w7panel.com/sidecar-container-template: fixture.container
  w7panel.com/sidecar-job-container-template: fixture.jobContainer
  w7panel.com/sidecar-volumes-template: fixture.volumes
`)
	writeTestFile(filepath.Join(dependencyDir, "values.yaml"), "{}\n")
	writeTestFile(filepath.Join(dependencyDir, "templates", "_sidecar.tpl"), `{{- define "fixture.init" -}}
- name: fixture-iptables
  image: fixture:latest
{{- end -}}
{{- define "fixture.container" -}}
- name: fixture-sidecar
  image: fixture:latest
{{- end -}}
{{- define "fixture.jobContainer" -}}
- name: fixture-sidecar
  image: fixture:latest
  restartPolicy: Always
{{- end -}}
{{- define "fixture.volumes" -}}
- name: fixture-volume
  emptyDir: {}
{{- end -}}
`)
	shellJob, err := loadHelmTemplate("shell-job.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(filepath.Join(chartDir, "templates", "site-shell-job.yaml"), shellJob)
	if err := ensureAppGroupHelper(filepath.Join(chartDir, "templates")); err != nil {
		t.Fatal(err)
	}
	helper, err := loadHelmTemplate("_w7panel-sidecars.tpl")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(filepath.Join(chartDir, "templates", "_w7panel-sidecars.tpl"), helper)
	commonHelpers, err := loadHelmTemplate("_helpers.tpl")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(filepath.Join(chartDir, "templates", "_helpers.tpl"), commonHelpers)
	rendered, err := exec.Command("helm", "template", "demo", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	content := string(rendered)
	for _, expected := range []string{
		"initContainers:",
		"name: fixture-iptables",
		"name: fixture-sidecar",
		"restartPolicy: Always",
		"name: fixture-volume",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("rendered Job does not contain %q:\n%s", expected, content)
		}
	}
}
