package helm

import (
	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"os"
	"os/exec"
	"path/filepath"
	"sigs.k8s.io/yaml"
	"strings"
	"testing"
)

func storageTestManifest(appType, mode string) logic2.Manifest {
	return logic2.Manifest{Application: logic2.Application{Identifie: "storage-app", Name: "Storage", Type: appType, Version: "1.0.0"}, Platform: logic2.Platform{
		BaseInfo: logic2.BaseInfo{Identifie: "storage-app", Name: "Storage"},
		Storage:  &logic2.Storage{Mode: mode}, Workload: logic2.Workload{Type: "Deployment"},
		Volumes:      []v1.Volume{{Name: "data", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{}}}, {Name: "fixed", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "fixed-existing"}}}},
		ContainerV2s: []logic2.ContainerV2{{Name: "web", Image: "example.invalid/app:v1", VolumeMounts: []v1.VolumeMount{{Name: "data", MountPath: "/data", SubPath: ""}, {Name: "fixed", MountPath: "/fixed"}}}},
	}}
}

func TestStorageModesTemplatePresence(t *testing.T) {
	for _, appType := range []string{"docker", "tradition", "system-image"} {
		for _, mode := range []string{"device", "partition", "", "unknown", "unset"} {
			t.Run(appType+"/"+mode, func(t *testing.T) {
				manifest := storageTestManifest(appType, mode)
				if mode == "unset" {
					manifest.Platform.Storage = nil
				}
				dir := t.TempDir()
				if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
					t.Fatal(err)
				}
				chart := filepath.Join(dir, "storage-app")
				_, err := os.Stat(filepath.Join(chart, "templates", "storage.yaml"))
				if mode == "device" {
					if err != nil {
						t.Fatal(err)
					}
				} else if !os.IsNotExist(err) {
					t.Fatalf("mode %q must not generate a PVC template: %v", mode, err)
				}
				raw, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				var values map[string]interface{}
				if err := yaml.Unmarshal(raw, &values); err != nil {
					t.Fatal(err)
				}
				if mode != "device" && mode != "partition" && values["storage"] != nil {
					t.Fatalf("unexpected storage defaults for mode %q: %v", mode, values["storage"])
				}
			})
		}
	}
}

func TestStorageModesRender(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm not installed")
	}
	for _, appType := range []string{"docker", "tradition", "system-image"} {
		for _, mode := range []string{"device", "partition"} {
			t.Run(appType+"/"+mode, func(t *testing.T) {
				manifest := storageTestManifest(appType, mode)
				dir := t.TempDir()
				if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
					t.Fatal(err)
				}
				if manifest.Platform.ContainerV2s[0].VolumeMounts[0].SubPath != "" {
					t.Fatal("source manifest mutated")
				}
				args := []string{"template", "install", filepath.Join(dir, "storage-app"), "--set", "storage.size=5Gi", "--set", "storage.className=test-sc"}
				if mode == "partition" {
					args = append(args, "--set", "PVC_NAME=existing-shared")
				}
				out, err := exec.Command("helm", args...).CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				text := string(out)
				if !strings.Contains(text, `claimName: "fixed-existing"`) {
					t.Fatal(text)
				}
				if mode == "device" {
					if strings.Count(text, "kind: PersistentVolumeClaim") != 1 || !strings.Contains(text, `claimName: "install-storage-app-storage"`) || !strings.Contains(text, `storage: "5Gi"`) {
						t.Fatal(text)
					}
					if !strings.Contains(text, "helm.sh/resource-policy: keep") || !strings.Contains(text, `storageClassName: "test-sc"`) {
						t.Fatal(text)
					}
				} else {
					if strings.Contains(text, "kind: PersistentVolumeClaim") || !strings.Contains(text, `claimName: "existing-shared"`) || strings.Contains(text, "subPath:") {
						t.Fatal(text)
					}
				}
				// Normal Helm rendering keeps metadata as part of the release even though the PVC is created early for install jobs.
				_, err = os.ReadFile(filepath.Join(dir, "storage-app", "values.yaml"))
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestStorageModesPreserveSavedConfig(t *testing.T) {
	for _, appType := range []string{"docker", "tradition", "system-image"} {
		for _, mode := range []string{"device", "partition"} {
			manifest := storageTestManifest(appType, mode)
			manifest.Platform.StartParams = []logic2.StartParams{{Name: "CUSTOM", ValuesText: "keep"}, {Name: "storage.size", Title: "已保存的名称", ValuesText: "%STORAGE_SIZE%"}}
			manifest.Platform.ContainerV2s[0].VolumeMounts[0].SubPath = "existing/site/path"
			dir := t.TempDir()
			if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "storage-app", "values.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]interface{}
			if err := yaml.Unmarshal(raw, &values); err != nil {
				t.Fatal(err)
			}
			params := values["startParams"].(map[string]interface{})
			if len(params) != 2 || params["CUSTOM"] == nil || params["storage.size"] == nil {
				t.Fatal(params)
			}
			if !strings.Contains(string(raw), "existing/site/path") {
				t.Fatal(string(raw))
			}
		}
	}
}

func TestStorageModesUpgradePreservesBinding(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm not installed")
	}
	for _, tc := range []struct {
		name, mode, oldClaim, subpath, newClaim string
	}{
		{"partition path", "partition", "shared", "old/data", "shared"},
		{"legacy root", "partition", "shared", "", "shared"},
		{"partition selection changed", "partition", "shared", "old/data", "different-shared"},
		{"device preserves shared claim", "device", "shared", "old/data", ""},
		{"device existing", "device", "install-storage-app-storage", "old/data", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			manifest := storageTestManifest("docker", tc.mode)
			if tc.mode == "partition" && tc.subpath != "" {
				manifest.Platform.ContainerV2s[0].VolumeMounts[0].SubPath = "%RANDOM_DIR%"
			}
			if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
				t.Fatal(err)
			}
			chart := filepath.Join(dir, "storage-app")
			helpersPath := filepath.Join(chart, "templates", "_helpers.tpl")
			raw, err := os.ReadFile(helpersPath)
			if err != nil {
				t.Fatal(err)
			}
			helpers := string(raw)
			helpers = strings.ReplaceAll(helpers, `lookup "apps/v1" "Deployment" $root.Release.Namespace $workloadName`, `(get $root.Values "fixtureWorkload")`)
			helpers = strings.ReplaceAll(helpers, `lookup "apps/v1" $kind $root.Release.Namespace (include "common.fullname" $root)`, `(get $root.Values "fixtureWorkload")`)
			if err := os.WriteFile(helpersPath, []byte(helpers), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.mode == "device" {
				pvcPath := filepath.Join(chart, "templates", "storage.yaml")
				raw, err = os.ReadFile(pvcPath)
				if err != nil {
					t.Fatal(err)
				}
				pvc := strings.ReplaceAll(string(raw), `lookup "v1" "PersistentVolumeClaim" .Release.Namespace $name`, `(.Values.fixturePVC | default dict)`)
				if err := os.WriteFile(pvcPath, []byte(pvc), 0600); err != nil {
					t.Fatal(err)
				}
			}
			fixture := `fixtureWorkload:
  spec:
    template:
      spec:
        volumes:
          - name: data
            persistentVolumeClaim:
              claimName: ` + tc.oldClaim + `
        containers:
          - name: web
            volumeMounts:
              - name: data
                mountPath: /data
                subPath: "` + tc.subpath + `"
fixturePVC:
  metadata:
    labels:
      w7panel.com/storage-owner: install
`
			path := filepath.Join(dir, "fixture.yaml")
			if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"template", "install", chart, "-f", path}
			if tc.newClaim != "" {
				args = append(args, "--set", "PVC_NAME="+tc.newClaim)
			}
			out, err := exec.Command("helm", args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(string(out), `claimName: "`+tc.oldClaim+`"`) {
				t.Fatalf("existing PVC was not preserved:\n%s", out)
			}
			if strings.Contains(string(out), "kind: PersistentVolumeClaim") {
				t.Fatalf("recreated existing PVC:\n%s", out)
			}
			if tc.mode == "partition" && tc.subpath != "" && !strings.Contains(string(out), "old/data") {
				t.Fatal(string(out))
			}
			if tc.mode == "partition" && tc.subpath == "" && strings.Contains(string(out), "subPath:") {
				t.Fatal(string(out))
			}
		})
	}
}
