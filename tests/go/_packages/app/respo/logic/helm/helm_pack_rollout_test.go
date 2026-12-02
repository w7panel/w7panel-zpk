package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestPackDeploymentPreservesUpdateStrategyAndReadinessProbe(t *testing.T) {
	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Demo",
			Identifie: "demo-app",
			Type:      commonlogic.Docker_App,
			Version:   "1.0.0",
		},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Name: "Demo", Identifie: "demo-app"},
			Workload: commonlogic.Workload{
				Type: commonlogic.K8sWorkloadTypeDeployment,
				UpdateStrategy: map[string]interface{}{
					"type": "RollingUpdate",
					"rollingUpdate": map[string]interface{}{
						"maxUnavailable": 0,
						"maxSurge":       1,
					},
				},
			},
			ContainerV2s: []commonlogic.ContainerV2{
				{
					Name:  "demo-app",
					Image: "example.invalid/demo-app:1.0.0",
					Ports: []v1.ContainerPort{{ContainerPort: 8080}},
					ReadinessProb: &v1.Probe{
						ProbeHandler: v1.ProbeHandler{HTTPGet: &v1.HTTPGetAction{
							Path: "/healthz",
							Port: intstr.FromInt32(8080),
						}},
					},
				},
			},
		},
	}

	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	rendered, err := exec.Command("helm", "template", "demo-app", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("render generated chart: %v\n%s", err, rendered)
	}
	content := string(rendered)
	for _, expected := range []string{
		"type: RollingUpdate",
		"maxUnavailable: 0",
		"maxSurge: 1",
		"readinessProbe:",
		"path: /healthz",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("rendered deployment does not contain %q:\n%s", expected, content)
		}
	}

	values, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(values), "readinessProbe:") {
		t.Fatalf("generated values do not contain readinessProbe:\n%s", values)
	}
}

func TestGenerateContainerValuesPreservesReadinessProbe(t *testing.T) {
	hc := &HelmPack{}
	values := hc.generateContainerV2Values(commonlogic.ContainerV2{
		Name:  "demo-app",
		Image: "example.invalid/demo-app:1.0.0",
		Ports: []v1.ContainerPort{{ContainerPort: 8080, Protocol: v1.ProtocolTCP}},
		ReadinessProb: &v1.Probe{ProbeHandler: v1.ProbeHandler{
			TCPSocket: &v1.TCPSocketAction{Port: intstr.FromInt32(8080)},
		}},
	}, commonlogic.Application{})

	probe, ok := values["readinessProbe"].(*v1.Probe)
	if !ok || probe.TCPSocket == nil || probe.TCPSocket.Port.IntVal != 8080 {
		t.Fatalf("unexpected readiness fallback: %#v", values["readinessProbe"])
	}
}
