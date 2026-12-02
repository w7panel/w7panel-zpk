package helm

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
)

func TestRandomDirMountUsesExistingSubPathHelper(t *testing.T) {
	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo-app", Type: commonlogic.Docker_App},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Identifie: "demo-app"},
			Workload: commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{
				Name: "main", Image: "nginx:latest",
				VolumeMounts: []v1.VolumeMount{{Name: "data", MountPath: "/data", SubPath: "%RANDOM_DIR%"}},
			}},
			Volumes: []v1.Volume{{
				Name:         "data",
				VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{}},
			}},
		},
	}

	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	values, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(values), `include "common.resolveStableSubPath"`) {
		t.Fatalf("random subPath does not use the upgrade compatibility helper:\n%s", values)
	}

	helpers, err := os.ReadFile(filepath.Join(chartDir, "templates", "_helpers.tpl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"common.resolveStableSubPath", `lookup "apps/v1" "Deployment"`, `lookup "apps/v1" "StatefulSet"`, `lookup "apps/v1" "DaemonSet"`} {
		if !strings.Contains(string(helpers), expected) {
			t.Fatalf("subPath helper missing %q:\n%s", expected, helpers)
		}
	}

	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	rendered, err := exec.Command("helm", "template", "demo-release", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	sum := sha256.Sum256([]byte("demo-release|default|demo-app|main|data|/data"))
	expectedSubPath := fmt.Sprintf("%x", sum)[:12]
	if !strings.Contains(string(rendered), "subPath: '"+expectedSubPath+"'") {
		t.Fatalf("new installation must retain the existing fallback algorithm, expected %q:\n%s", expectedSubPath, rendered)
	}
}
