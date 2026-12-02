package helm

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestServiceTargetPortsReferenceRenderedContainerNames(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "named-port-demo", Type: commonlogic.Docker_App},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Identifie: "named-port-demo"},
			Workload: commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "main", Image: "example:test", Ports: []v1.ContainerPort{
				{Name: "custom-input-name", ContainerPort: 9000, HostPort: 19000, Protocol: v1.ProtocolTCP},
				{ContainerPort: 5353, Protocol: v1.ProtocolUDP},
			}}},
		},
	}
	dir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("helm", "template", "test", filepath.Join(dir, manifest.Application.Identifie)).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, output)
	}
	containerPorts := map[string]int32{}
	var services []v1.Service
	for _, document := range strings.Split(string(output), "\n---") {
		var meta struct {
			Kind string `json:"kind"`
		}
		if err := yaml.Unmarshal([]byte(document), &meta); err != nil {
			t.Fatal(err)
		}
		switch meta.Kind {
		case "Deployment":
			var deployment appsv1.Deployment
			if err := yaml.Unmarshal([]byte(document), &deployment); err != nil {
				t.Fatal(err)
			}
			for _, container := range deployment.Spec.Template.Spec.Containers {
				for _, port := range container.Ports {
					containerPorts[port.Name] = port.ContainerPort
				}
			}
		case "Service":
			var service v1.Service
			if err := yaml.Unmarshal([]byte(document), &service); err != nil {
				t.Fatal(err)
			}
			services = append(services, service)
		}
	}
	if len(services) != 2 {
		t.Fatalf("expected ClusterIP and LoadBalancer Services, got %d", len(services))
	}
	if containerPorts["port-9000"] != 9000 || containerPorts["port-5353"] != 5353 {
		t.Fatalf("unexpected container ports: %#v", containerPorts)
	}
	for _, service := range services {
		for _, port := range service.Spec.Ports {
			name := port.TargetPort.StrVal
			if name == "" || containerPorts[name] == 0 {
				t.Fatalf("Service %s target %v does not reference a container port", service.Name, port.TargetPort)
			}
			expectedPort := containerPorts[name]
			if service.Spec.Type == v1.ServiceTypeLoadBalancer {
				expectedPort = 19000
			}
			if port.Port != expectedPort {
				t.Fatalf("Service %s exposed port changed: %d, want %d", service.Name, port.Port, expectedPort)
			}
		}
	}
}
