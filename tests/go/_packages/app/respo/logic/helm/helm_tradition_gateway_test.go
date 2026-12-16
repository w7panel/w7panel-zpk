package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestTraditionGatewayMetadataBelongsToToolChart(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	for _, kind := range []string{commonlogic.TraditionApp, commonlogic.Docker_App} {
		t.Run(kind, func(t *testing.T) {
			manifest := commonlogic.Manifest{
				Application: commonlogic.Application{Name: "Example", Identifie: "example-app", Version: "1.0.0", Type: kind},
				Platform: commonlogic.Platform{
					BaseInfo:     commonlogic.BaseInfo{Identifie: "example-app"},
					Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
					ContainerV2s: []commonlogic.ContainerV2{{Name: "php", Image: "php:8.3-fpm", Ports: []v1.ContainerPort{{Name: "php", ContainerPort: 9000}}}},
				},
			}
			output := t.TempDir()
			if err := NewHelmPack(manifest, nil, output, "0.1.0", false, "").PackToHelm(); err != nil {
				t.Fatal(err)
			}
			chartDir := filepath.Join(output, manifest.Application.Identifie)
			data, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]interface{}
			if err = yaml.Unmarshal(data, &values); err != nil {
				t.Fatal(err)
			}
			if _, found := values["traditionGateway"]; found {
				t.Fatal("tool capabilities must be declared by the tool chart")
			}
			out, err := exec.Command("helm", "template", "example", chartDir, "--show-only", "templates/workload.yaml").CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			var deployment struct {
				Metadata struct {
					Annotations map[string]string `json:"annotations"`
				} `json:"metadata"`
			}
			if err = yaml.Unmarshal(out, &deployment); err != nil {
				t.Fatal(err)
			}
			if _, found := deployment.Metadata.Annotations["w7.cc/tradition-gateway"]; found {
				t.Fatalf("application workload must not declare tool capabilities: %s", out)
			}
		})
	}
}
