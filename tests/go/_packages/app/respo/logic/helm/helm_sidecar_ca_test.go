package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestImportedHelmRegisteredSiteCAForMainAndChild(t *testing.T) {
	for _, child := range []bool{false, true} {
		name := "main"
		if child {
			name = "child"
		}
		t.Run(name, func(t *testing.T) {
			chart := t.TempDir()
			if err := writeYAMLFile(filepath.Join(chart, "values.yaml"), map[string]interface{}{
				"podAnnotations":  map[string]interface{}{"keep": "original", "w7panel.com/inject-root-ca": "false"},
				"w7panelArtifact": map[string]interface{}{"serviceAccountName": "existing"},
			}); err != nil {
				t.Fatal(err)
			}
			packer := &HelmPack{Manifest: commonlogic.Manifest{Application: commonlogic.Application{RegisterSite: true}}, IsSubFormula: child, Sidecars: []HelmSidecar{{Chart: "fixture-sidecar"}}}
			if err := packer.configureHelmSidecarHost(chart); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]interface{}
			if err := yaml.Unmarshal(data, &values); err != nil {
				t.Fatal(err)
			}
			annotations := values["podAnnotations"].(map[string]interface{})
			if annotations["w7panel.com/inject-root-ca"] != "true" || annotations["keep"] != "original" {
				t.Fatal(annotations)
			}
			artifact := values["w7panelArtifact"].(map[string]interface{})
			if artifact["sharedSidecarResources"] != child || artifact["serviceAccountName"] != "existing" {
				t.Fatal(artifact)
			}
			if _, err := exec.LookPath("helm"); err != nil {
				t.Skip("helm not installed")
			}
			dep := filepath.Join(chart, "charts", "fixture-sidecar")
			if err := os.MkdirAll(dep, 0755); err != nil {
				t.Fatal(err)
			}
			if err := writeYAMLFile(filepath.Join(dep, "Chart.yaml"), map[string]interface{}{"apiVersion": "v2", "name": "fixture-sidecar", "version": "0.1.0", "type": "library"}); err != nil {
				t.Fatal(err)
			}
			if err := writeYAMLFile(filepath.Join(chart, "Chart.yaml"), map[string]interface{}{"apiVersion": "v2", "name": "test-host", "version": "0.1.0", "dependencies": []map[string]interface{}{{"name": "fixture-sidecar", "version": "0.1.0", "repository": "file://charts/fixture-sidecar"}}}); err != nil {
				t.Fatal(err)
			}
			templates := filepath.Join(chart, "templates")
			if err := os.MkdirAll(templates, 0755); err != nil {
				t.Fatal(err)
			}
			if err := packer.generateSidecarHelpersTemplate(templates); err != nil {
				t.Fatal(err)
			}
			source := `apiVersion: v1
kind: Pod
metadata:
  name: host
  annotations:
    {{- include "w7panel.podAnnotations" . | nindent 4 }}
spec:
  containers: [{name: main, image: busybox}]
`
			if err := os.WriteFile(filepath.Join(templates, "pod.yaml"), []byte(source), 0644); err != nil {
				t.Fatal(err)
			}
			rendered, err := exec.Command("helm", "template", "test", chart).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, rendered)
			}
			var pod struct {
				Metadata struct{ Annotations map[string]string }
			}
			if err := yaml.Unmarshal(rendered, &pod); err != nil {
				t.Fatal(err)
			}
			if pod.Metadata.Annotations["w7.cc/inject-root-ca"] != "true" || pod.Metadata.Annotations["w7panel.com/inject-root-ca"] != "true" {
				t.Fatalf("missing CA in rendered pod: %s", rendered)
			}
		})
	}
}

func TestImportedHelmUnregisteredSiteDoesNotEnableCA(t *testing.T) {
	chart := t.TempDir()
	if err := writeYAMLFile(filepath.Join(chart, "values.yaml"), map[string]interface{}{"podAnnotations": map[string]interface{}{"w7panel.com/inject-root-ca": "false"}}); err != nil {
		t.Fatal(err)
	}
	packer := &HelmPack{Sidecars: []HelmSidecar{{Chart: "w7panel-cloudnoauth"}}}
	if err := packer.configureHelmSidecarHost(chart); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]interface{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	if values["podAnnotations"].(map[string]interface{})["w7panel.com/inject-root-ca"] != "false" {
		t.Fatal(values)
	}
}

func TestImportedHelmRegisteredSiteCAWithoutSidecarReference(t *testing.T) {
	for _, child := range []bool{false, true} {
		chart := t.TempDir()
		packer := &HelmPack{IsSubFormula: child, Manifest: commonlogic.Manifest{Application: commonlogic.Application{RegisterSite: true}}}
		if err := packer.configureHelmSidecarHost(chart); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]interface{}
		if err := yaml.Unmarshal(data, &values); err != nil {
			t.Fatal(err)
		}
		if values["podAnnotations"].(map[string]interface{})["w7panel.com/inject-root-ca"] != "true" {
			t.Fatal(values)
		}
	}
}
