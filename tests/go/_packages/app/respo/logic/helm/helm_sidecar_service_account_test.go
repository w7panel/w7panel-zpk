package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	corev1 "k8s.io/api/core/v1"
)

func TestSidecarResourcesReceiveArtifactServiceAccount(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	tests := []struct {
		name              string
		clusterPrivileged bool
		want              string
	}{
		{name: "default account", want: "default"},
		{name: "generated privileged account", clusterPrivileged: true, want: "site-instance-demo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outputDir := t.TempDir()
			manifest := commonlogic.Manifest{
				Application: commonlogic.Application{
					Name:              "Demo",
					Identifie:         "demo",
					Type:              commonlogic.Docker_App,
					ClusterPrivileged: tt.clusterPrivileged,
				},
				Platform: commonlogic.Platform{
					BaseInfo: commonlogic.BaseInfo{Name: "Demo", Identifie: "demo"},
					Workload: commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
					ContainerV2s: []commonlogic.ContainerV2{{
						Name:  "demo",
						Image: "example.invalid/demo:latest",
						Ports: []corev1.ContainerPort{{ContainerPort: 8080}},
					}},
				},
			}
			packer := NewHelmPack(manifest, nil, outputDir, "0.1.0", false, "")
			packer.Sidecars = []HelmSidecar{{Chart: "fixture-sidecar"}}

			dependencyDir := filepath.Join(outputDir, "demo", "charts", "fixture-sidecar")
			if err := os.MkdirAll(filepath.Join(dependencyDir, "templates"), 0o755); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"Chart.yaml": `apiVersion: v2
name: fixture-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7panel.com/sidecar-resources-template: fixture.resources
`,
				"values.yaml": "{}\n",
				"templates/_sidecar.tpl": `{{- define "fixture.resources" -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: fixture-sidecar-artifact
data:
  serviceAccountName: {{ .W7PanelArtifact.serviceAccountName | quote }}
{{- end -}}
`,
			}
			for name, content := range files {
				path := filepath.Join(dependencyDir, name)
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if err := packer.PackToHelm(); err != nil {
				t.Fatal(err)
			}
			rendered, err := exec.Command("helm", "template", "site-instance", filepath.Join(outputDir, "demo")).CombinedOutput()
			if err != nil {
				t.Fatalf("helm template failed: %v\n%s", err, rendered)
			}
			content := string(rendered)
			wantResource := `serviceAccountName: "` + tt.want + `"`
			if !strings.Contains(content, wantResource) {
				t.Fatalf("sidecar resource does not contain %q:\n%s", wantResource, content)
			}
			wantPod := "serviceAccountName: " + tt.want
			if !strings.Contains(content, wantPod) {
				t.Fatalf("workload does not contain %q:\n%s", wantPod, content)
			}
		})
	}
}
