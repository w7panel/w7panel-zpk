package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestPackSystemImage(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	hostUsers := false
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name: "Ubuntu", Identifie: "demo-ubuntu", Type: commonlogic.SystemImageApp,
			Annotation: map[string]interface{}{
				"w7panel.com/system_image_category": "operating-system",
				"w7panel.com/image_version":         "22.04,24.04",
			},
		},
		Platform: commonlogic.Platform{
			BaseInfo:         commonlogic.BaseInfo{Name: "Ubuntu", Identifie: "demo-ubuntu"},
			Workload:         commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			RuntimeClassName: "sysbox-runc",
			HostUsers:        &hostUsers,
			Shells:           []commonlogic.Shell{{Title: "初始化", Type: "post-install", Shell: "true"}},
			ContainerV2s: []commonlogic.ContainerV2{{
				Name: "ubuntu-runtime", Image: "registry.example.com:5000/ubuntu:{version}",
				Command:      []string{"/sbin/init"},
				VolumeMounts: []v1.VolumeMount{{Name: "system-rootfs", MountPath: "/system-rootfs"}},
			}},
			StartParams: []commonlogic.StartParams{
				{Name: "IMAGE_VERSION", Title: "镜像版本", Type: "select", Required: true, ValuesText: "22.04|24.04"},
				{Name: "global.cluster.storageSize", Title: "存储大小", Required: true, ValuesText: "%STORAGE_SIZE%"},
			},
			Volumes: []v1.Volume{{
				Name: "system-rootfs",
				VolumeSource: v1.VolumeSource{
					PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{},
				},
			}},
		},
	}
	manifest.Application.Annotation["sysbox/rootfs-rw-layer"] = `[{"name":"ubuntu-runtime","volumeName":"system-rootfs","path":"system-rootfs/${RELEASE_NAME}/demo-ubuntu-${IMAGE_VERSION}/system","persistentSpecialMounts":true}]`

	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}
	if manifest.Platform.ContainerV2s[0].Image != "registry.example.com:5000/ubuntu:{version}" {
		t.Fatal("packaging changed the image in the source manifest")
	}
	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	values, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	workload, err := os.ReadFile(filepath.Join(chartDir, "templates", "workload.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	valuesText := string(values)
	for _, expected := range []string{
		"preserveRuntimeConfig: true",
		"IMAGE_VERSION: 22.04|24.04",
		"tag: '{{ .Values.IMAGE_VERSION }}'",
		"name: sysbox-runc",
		"sysbox/rootfs-rw-layer:",
		"volumeName",
		".Release.Name",
		"system-rootfs",
		"name: demo-ubuntu",
	} {
		if !strings.Contains(valuesText, expected) {
			t.Fatalf("values.yaml missing %q:\n%s", expected, valuesText)
		}
	}
	for _, expected := range []string{
		"hostUsers: {{ .Values.hostUsers }}",
		"runtimeClassName: {{ .Values.runtimeClass.name }}",
		"image: \"{{ .image.repository }}:{{ tpl .image.tag $rootCtx }}\"",
	} {
		if !strings.Contains(string(workload), expected) {
			t.Fatalf("workload template missing %q:\n%s", expected, workload)
		}
	}
	rendered, err := exec.Command("helm", "template", "demo-ubuntu", chartDir,
		"--set-string", "IMAGE_VERSION=22.04", "--set-string", "PVC_NAME=demo-ubuntu-pvc").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	for _, expected := range []string{
		"runtimeClassName: sysbox-runc",
		"enableServiceLinks: false",
		"hostUsers: false",
		"image: \"registry.example.com:5000/ubuntu:22.04\"",
		"command:",
		"- /sbin/init",
		"claimName: \"demo-ubuntu-pvc\"",
		"mountPath: /system-rootfs",
		`name":"ubuntu-runtime"`,
		"system-rootfs/demo-ubuntu/demo-ubuntu-22.04/system",
	} {
		if !strings.Contains(string(rendered), expected) {
			t.Fatalf("rendered workload missing %q:\n%s", expected, rendered)
		}
	}
	if strings.Contains(string(rendered), "kind: PersistentVolumeClaim") {
		t.Fatalf("system image chart must not create a PVC:\n%s", rendered)
	}
	if strings.Count(string(rendered), "sysbox/rootfs-rw-layer:") != 1 {
		t.Fatalf("sysbox rootfs annotation must only be rendered on the workload pod:\n%s", rendered)
	}
}

func TestPackGPURuntimeClass(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	var manifest commonlogic.Manifest
	if err := yaml.Unmarshal([]byte(`
application:
  identifie: w7-gpu-demo
  name: GPU Demo
  type: docker
platform:
  runtimeClassName: nvidia
  workload:
    type: Deployment
  container-v2:
    - name: gpu-demo
      image: nginx:latest
      resources:
        limits:
          nvidia.com/gpu: "1"
        requests:
          nvidia.com/gpu: "1"
`), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Platform.RuntimeClassName != "nvidia" {
		t.Fatalf("runtimeClassName was not decoded: %#v", manifest.Platform)
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}
	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	rendered, err := exec.Command("helm", "template", "gpu-demo", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	for _, expected := range []string{
		"runtimeClassName: nvidia",
	} {
		if !strings.Contains(string(rendered), expected) {
			t.Fatalf("rendered workload missing %q:\n%s", expected, rendered)
		}
	}
	if strings.Contains(string(rendered), "enableServiceLinks: false") {
		t.Fatalf("non-Sysbox runtime class must not disable service links:\n%s", rendered)
	}
}
