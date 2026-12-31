package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

func cloudDesktopFixture(mode string) commonlogic.Manifest {
	hostUsers, required := false, true
	shmSize := resource.MustParse("384Mi")
	return commonlogic.Manifest{
		Application: commonlogic.Application{Name: "自定义桌面", Identifie: "demo-desktop", Type: commonlogic.CloudDesktopApp},
		Platform: commonlogic.Platform{
			CloudDesktop: &commonlogic.CloudDesktop{
				ImageVersions: []string{"v1", "v2"},
				RootFS: []commonlogic.SysboxRootFS{{
					Name: "custom", VolumeName: "system-rootfs",
					Path: "system-rootfs/${RELEASE_NAME}/demo-${IMAGE_VERSION}/system",
				}},
			},
			Storage: &commonlogic.Storage{Mode: mode}, RuntimeClassName: "sysbox-runc", HostUsers: &hostUsers,
			Workload: commonlogic.Workload{Type: "Deployment", UpdateStrategy: map[string]interface{}{"type": "Recreate"}},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "custom", Image: "example.test/desktop:{version}", Command: []string{"/custom/start"}, Args: []string{"--serve"},
				SecurityContext: &corev1.SecurityContext{AppArmorProfile: &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeUnconfined}},
				Ports:           []corev1.ContainerPort{{Name: "web", ContainerPort: 6901, Protocol: corev1.ProtocolTCP}},
				Env:             []corev1.EnvVar{{Name: "CUSTOM_OPTION", Value: "keep"}},
				VolumeMounts:    []corev1.VolumeMount{{Name: "my-shm", MountPath: "/dev/shm"}},
			}},
			Volumes: []corev1.Volume{
				{Name: "system-rootfs", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{}}},
				{Name: "my-shm", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory, SizeLimit: &shmSize}}},
			},
			StartParams: []commonlogic.StartParams{
				{Name: "IMAGE_VERSION", Type: "select", Options: []string{"v1", "v2"}, ValuesText: "v1", Required: true},
				{Name: "DOMAIN_URL", ValuesText: "%DOMAIN_URL%", Required: true},
				{Name: "PVC_NAME", ValuesText: "%PVC_NAME%", Required: true},
			},
			Ingress: []commonlogic.Ingress{{Name: "custom", DomainParam: "DOMAIN_URL", Required: &required, Routes: []commonlogic.IngressRoute{{Path: "/", Backend: commonlogic.IngressBackend{Name: "demo-desktop", Port: 6901, Match: "Prefix"}}}}},
		},
		Bindings: []commonlogic.Bindings{{Name: "founder", Title: "创始人", Support: "thirdparty_cd", Status: 1, LoadMode: "iframe",
			BackendConfig: commonlogic.BackendConfig{Type: "internal", BackendUrl: "${DOMAIN_URL}"},
			Menu:          []commonlogic.Menu{{Do: "home", Title: "自定义工作台", IsDefault: 1}},
		}},
	}
}

func TestCloudDesktopLoadKeepsAuthoredConfiguration(t *testing.T) {
	manifest := cloudDesktopFixture("partition")
	normalized := commonlogic.GetManifestV2(manifest)
	if !reflect.DeepEqual(normalized.Platform.ContainerV2s, manifest.Platform.ContainerV2s) ||
		!reflect.DeepEqual(normalized.Platform.Volumes, manifest.Platform.Volumes) ||
		!reflect.DeepEqual(normalized.Bindings, manifest.Bindings) ||
		!reflect.DeepEqual(normalized.Platform.StartParams, manifest.Platform.StartParams) {
		t.Fatal("loading a cloud desktop rewrote its authored configuration")
	}
	empty := commonlogic.GetManifestV2(commonlogic.Manifest{Application: commonlogic.Application{Type: commonlogic.CloudDesktopApp}})
	if len(empty.Platform.ContainerV2s) != 0 || len(empty.Platform.Volumes) != 0 || len(empty.Platform.StartParams) != 0 || len(empty.Bindings) != 0 || len(empty.Platform.Depends) != 0 {
		t.Fatal("loading a cloud desktop injected configuration")
	}
}

func TestPackCloudDesktopAuthoredConfiguration(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	for _, mode := range []string{"partition", "device"} {
		t.Run(mode, func(t *testing.T) {
			manifest := cloudDesktopFixture(mode)
			before, _ := json.Marshal(manifest)
			dir := t.TempDir()
			if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
				t.Fatal(err)
			}
			after, _ := json.Marshal(manifest)
			if string(before) != string(after) {
				t.Fatal("packaging modified source manifest")
			}
			chart := filepath.Join(dir, "demo-desktop")
			installValues, _ := yaml.Marshal(map[string]interface{}{"IMAGE_VERSION": "v2", "DOMAIN_URL": "http://desktop.example.test", "PVC_NAME": "desktop-data"})
			valuesFile := filepath.Join(dir, "install.yaml")
			if err := os.WriteFile(valuesFile, installValues, 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("helm", "lint", chart, "-f", valuesFile).CombinedOutput(); err != nil {
				t.Fatalf("helm lint: %v\n%s", err, out)
			}
			out, err := exec.Command("helm", "template", "desktop", chart, "-f", valuesFile).CombinedOutput()
			if err != nil {
				t.Fatalf("helm template: %v\n%s", err, out)
			}
			var workload appsv1.Deployment
			kinds := map[string]int{}
			for _, doc := range strings.Split(string(out), "\n---") {
				var header struct{ Kind string }
				if err := yaml.Unmarshal([]byte(doc), &header); err != nil {
					t.Fatal(err)
				}
				kinds[header.Kind]++
				if header.Kind == "Deployment" {
					if err := yaml.Unmarshal([]byte(doc), &workload); err != nil {
						t.Fatal(err)
					}
				}
			}
			pod := workload.Spec.Template.Spec
			if pod.RuntimeClassName == nil || *pod.RuntimeClassName != "sysbox-runc" || pod.HostUsers == nil || *pod.HostUsers {
				t.Fatal("authored Sysbox configuration lost")
			}
			c := pod.Containers[0]
			if c.SecurityContext == nil || c.SecurityContext.AppArmorProfile == nil || c.SecurityContext.AppArmorProfile.Type != corev1.AppArmorProfileTypeUnconfined {
				t.Fatal("authored AppArmor profile was not rendered")
			}
			if c.Image != "example.test/desktop:v2" || !reflect.DeepEqual(c.Command, []string{"/custom/start"}) || c.Ports[0].ContainerPort != 6901 {
				t.Fatal("desktop configuration was overwritten")
			}
			for _, env := range c.Env {
				if strings.HasPrefix(env.Name, "SELKIES_") || env.Name == "DESKTOP_PASSWORD" {
					t.Fatal("vendor-specific environment injected")
				}
			}
			if got := workload.Annotations["sysrunc.io/rootfs-disk-volume"]; got != "system-rootfs" {
				t.Fatalf("unexpected workload rootfs volume: %q", got)
			}
			if _, found := workload.Spec.Template.Annotations["sysrunc.io/rootfs-disk-volume"]; found {
				t.Fatal("rootfs disk volume must only be set on the workload")
			}
			raw := workload.Spec.Template.Annotations["sysrunc.io/rootfs-rw-layer"]
			var layers []map[string]string
			wantLayers := []map[string]string{{"name": "custom", "volumeName": "system-rootfs", "path": "system-rootfs/desktop/demo-v2/system"}}
			if err := json.Unmarshal([]byte(raw), &layers); err != nil || !reflect.DeepEqual(layers, wantLayers) {
				t.Fatalf("unexpected rootfs annotation: %q, err: %v", raw, err)
			}
			if len(c.VolumeMounts) != 1 || c.VolumeMounts[0].Name != "my-shm" {
				t.Fatal("configured volumes were replaced")
			}
			if kinds["Secret"] != 0 || kinds["Service"] == 0 || kinds["Ingress"] == 0 || kinds["MicroApp"] == 0 {
				t.Fatalf("unexpected resources: %v", kinds)
			}
			if (mode == "device") != (kinds["PersistentVolumeClaim"] == 1) {
				t.Fatalf("incorrect storage ownership: %v", kinds)
			}
			if !strings.Contains(string(out), `serverUrl: "http://desktop.example.test"`) || !strings.Contains(string(out), "自定义工作台") {
				t.Fatal("authored menu URL or title was rewritten")
			}
		})
	}
}

func TestPackCloudDesktopRetainsHelmInputPriority(t *testing.T) {
	manifest := commonlogic.Manifest{Application: commonlogic.Application{Identifie: "custom-helm", Type: commonlogic.CloudDesktopApp},
		Platform: commonlogic.Platform{Helm: commonlogic.Helm{DependYamls: []commonlogic.HelmDependYaml{{Name: "desktop.yaml", Yaml: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: custom-desktop\n"}}}}}
	dir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
		t.Fatalf("cloud desktop must use the existing Helm input priority: %v", err)
	}
}
