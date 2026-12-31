package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestRenderHelmValuesPlaceholdersInAnnotations(t *testing.T) {
	annotations := map[string]interface{}{
		"sysrunc.io/rootfs-rw-layer": `[{"name":"demo-${IMAGE_VERSION}","path":"www/server/${RELEASE_NAME}/demo-${IMAGE_VERSION}/system"}]`,
		"app.w7panel.com/enabled":    true,
	}

	rendered := renderHelmValuesPlaceholdersInAnnotations(annotations)
	want := `[{"name":"demo-{{ .Values.IMAGE_VERSION }}","path":"www/server/{{ .Release.Name }}/demo-{{ .Values.IMAGE_VERSION }}/system"}]`
	if rendered["sysrunc.io/rootfs-rw-layer"] != want {
		t.Fatalf("rendered annotation = %q, want %q", rendered["sysrunc.io/rootfs-rw-layer"], want)
	}
	if rendered["app.w7panel.com/enabled"] != true {
		t.Fatalf("non-string annotation changed: %#v", rendered["app.w7panel.com/enabled"])
	}
	if annotations["sysrunc.io/rootfs-rw-layer"] == rendered["sysrunc.io/rootfs-rw-layer"] {
		t.Fatal("source manifest annotation was mutated")
	}
}

func TestAnnotationPlatformPlaceholderRendersSelectedValue(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Demo",
			Identifie: "demo",
			Type:      commonlogic.Docker_App,
			Annotation: map[string]interface{}{
				"w7panel.com/core-app": "true", "w7panel.com/deny-delete": "true", "w7panel.com/official-app": "true",
				"w7.cc/official-app":      "true",
				"addon.w7panel.com/extra": "group-only", "app.w7panel.com/runtime": "pod-only",
				"w7panel.com/skip-appgroup-scheduling": "true", "w7panel.com/ticket": "private-ticket", "example.org/private": "private-other",
				"addon.w7panel.com/ticket":            "private-addon-ticket",
				"addon.w7panel.com/panel-install-url": "private-url",
				"addon.w7panel.com/notify-installed":  "private-receipt",
				"w7panel.com/app-attribute":           `["core-app","deny-delete"]`,
				"sysrunc.io/rootfs-rw-layer":          `[{"name":"demo-${IMAGE_VERSION}","path":"www/server/${RELEASE_NAME}/demo-${IMAGE_VERSION}/system"}]`,
			},
		},
		Platform: commonlogic.Platform{
			BaseInfo:     commonlogic.BaseInfo{Name: "Demo", Identifie: "demo"},
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "demo", Image: "nginx:alpine"}},
			StartParams:  []commonlogic.StartParams{{Name: "IMAGE_VERSION", ValuesText: "8.0|7.4"}},
		},
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}
	rendered, err := exec.Command(
		"helm", "template", "demo", filepath.Join(outputDir, "demo"),
		"--set-string", "IMAGE_VERSION=7.4",
		"--set-string", `podAnnotations.addon\.w7panel\.com/extra=group-only`,
		"--set-string", `annotations.w7panel\.com/skip-appgroup-scheduling=true`,
		"--set-string", `annotations.w7panel\.com/core-app=true`,
		"--set-string", `podAnnotations.w7panel\.com/deny-delete=true`,

		"--set-string", `podAnnotations.example\.org/native=kept`,
	).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	content := string(rendered)
	if !strings.Contains(content, "example.org/native: kept") || !strings.Contains(content, "app.w7panel.com/runtime: pod-only") || strings.Contains(content, "group-only") || strings.Contains(content, "private-") || strings.Contains(content, "w7panel.com/skip-appgroup-scheduling") {
		t.Fatal("incorrect Pod annotation routing")
	}
	chart, err := os.ReadFile(filepath.Join(outputDir, "demo", "Chart.yaml"))
	if err != nil || strings.Contains(string(chart), "addon.w7panel.com/") || strings.Contains(string(chart), "pod-only") {
		t.Fatal(string(chart), err)
	}
	if strings.Contains(content, "w7panel.com/core-app") || strings.Contains(content, "w7panel.com/deny-delete") || strings.Contains(content, "w7panel.com/official-app") || strings.Contains(content, "w7panel.com/app-attribute") || strings.Contains(content, "w7.cc/deny-delete:") || strings.Contains(content, "w7.cc/core-app:") || strings.Contains(content, "w7.cc/official-app:") {
		t.Fatal("AppGroup attributes leaked into the rendered workload")
	}
	if !strings.Contains(content, `www/server/demo/demo-7.4/system`) {
		t.Fatalf("selected image version was not rendered in annotation:\n%s", content)
	}
	if strings.Contains(content, "${IMAGE_VERSION}") || strings.Contains(content, "${RELEASE_NAME}") ||
		strings.Contains(content, "{{ .Values.IMAGE_VERSION }}") {
		t.Fatalf("rendered annotation still contains an unresolved placeholder:\n%s", content)
	}
}
