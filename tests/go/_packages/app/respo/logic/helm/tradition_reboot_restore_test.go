package helm

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
)

func TestTraditionWorkloadIncludesSystemRebootRestoreAnnotation(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name: "PHP", Identifie: "php-env", Type: commonlogic.TraditionApp,
			Annotation: map[string]interface{}{
				"app.w7panel.com/system-reboot-restore": "false",
				"sysbox/rootfs-rw-layer":                `[{"name":"php-server","volumeName":"site-storage","path":"www/${RELEASE_NAME}/server/system/8.3","persistentSpecialMounts":true}]`,
			},
		},
		Platform: commonlogic.Platform{
			BaseInfo:         commonlogic.BaseInfo{Name: "PHP", Identifie: "php-env"},
			Workload:         commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			RuntimeClassName: "sysbox-runc",
			ContainerV2s: []commonlogic.ContainerV2{{
				Name: "php-server", Image: "php:8.3",
				VolumeMounts: []v1.VolumeMount{{Name: traditionStorageVolumeName, MountPath: "/www/wwwroot"}},
			}},
			Volumes: []v1.Volume{{
				Name: traditionStorageVolumeName,
				VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{
					ClaimName: "w7-sitemanager-site-manager",
				}},
			}},
		},
	}
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}
	rendered, err := exec.Command("helm", "template", "php-env", filepath.Join(outputDir, "php-env")).CombinedOutput()
	if err != nil {
		t.Fatalf("render generated chart: %v\n%s", err, rendered)
	}
	content := string(rendered)
	if !strings.Contains(content, `app.w7panel.com/system-reboot-restore: "false"`) {
		t.Fatalf("rendered environment is missing reboot restore annotation:\n%s", content)
	}
	if !strings.Contains(content, `www/php-env/server/system/8.3`) {
		t.Fatalf("environment workload is missing the generated sysbox rootfs annotation:\n%s", content)
	}
}

func TestTraditionHelmValuesDoNotInferSysboxFromImageLanguage(t *testing.T) {
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Type: commonlogic.TraditionApp,
			Annotation: map[string]interface{}{
				"w7panel.com/image_language": "php",
			},
		},
		Platform: commonlogic.Platform{
			ContainerV2s: []commonlogic.ContainerV2{{Name: "php-server", Image: "php:8.3"}},
		},
	}
	packer := NewHelmPack(manifest, nil, t.TempDir(), "0.1.0", false, "")
	gotPlatform := packer.traditionAppHelmValuesOptions().platform
	if gotPlatform.RuntimeClassName != "" {
		t.Fatalf("runtimeClassName was inferred from image language: %q", gotPlatform.RuntimeClassName)
	}
	if _, exists := packer.Manifest.Application.Annotation["sysbox/rootfs-rw-layer"]; exists {
		t.Fatalf("rootfs annotation was inferred: %#v", packer.Manifest.Application.Annotation)
	}
}
