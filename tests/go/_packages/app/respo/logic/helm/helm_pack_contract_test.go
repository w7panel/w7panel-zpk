package helm

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// Render offline and decode Kubernetes objects instead of asserting only text.
func renderContractChart(t *testing.T, chartPath string, overrides map[string]interface{}, options ...string) []unstructured.Unstructured {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	values, err := yaml.Marshal(overrides)
	if err != nil {
		t.Fatal(err)
	}
	valuesPath := filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(valuesPath, values, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"template", "contract", chartPath, "--namespace", "isolated", "--values", valuesPath}
	rendered, err := exec.Command("helm", append(args, options...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("render chart: %v\n%s", err, rendered)
	}
	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(rendered), 4096)
	var objects []unstructured.Unstructured
	for {
		var object unstructured.Unstructured
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode rendered YAML: %v\n%s", err, rendered)
		}
		if len(object.Object) != 0 {
			objects = append(objects, object)
		}
	}
	return objects
}

func contractObjectsOfKind(objects []unstructured.Unstructured, kind string) []unstructured.Unstructured {
	var result []unstructured.Unstructured
	for _, object := range objects {
		if object.GetKind() == kind {
			result = append(result, object)
		}
	}
	return result
}

func contractManifest() commonlogic.Manifest {
	return commonlogic.Manifest{
		Application: commonlogic.Application{Name: "Contract", Identifie: "contract-app", Type: commonlogic.Docker_App, Version: "1.2.3"},
		Platform: commonlogic.Platform{
			BaseInfo:     commonlogic.BaseInfo{Name: "Contract", Identifie: "contract-app"},
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "web", Image: "example.invalid/web:1.2.3", Ports: []v1.ContainerPort{{ContainerPort: 8080, Protocol: v1.ProtocolTCP}}}},
		},
	}
}

func packContractChart(t *testing.T, manifest commonlogic.Manifest) string {
	t.Helper()
	dir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, dir, false, ""); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, manifest.Application.Identifie)
}

func TestGeneratedWorkloadKindsAndStorageContract(t *testing.T) {
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		t.Run(kind, func(t *testing.T) {
			manifest := contractManifest()
			manifest.Platform.Workload.Type = kind
			if kind == "Deployment" {
				manifest.Platform.Workload.UpdateStrategy = map[string]interface{}{"type": "Recreate"}
			} else {
				manifest.Platform.Workload.UpdateStrategy = map[string]interface{}{"type": "OnDelete"}
			}
			manifest.Platform.Volumes = []v1.Volume{
				{Name: "data", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{}}},
				{Name: "shared", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "shared-existing"}}},
				{Name: "scratch", VolumeSource: v1.VolumeSource{EmptyDir: &v1.EmptyDirVolumeSource{}}},
			}
			manifest.Platform.VolumeClaimTemplates = []v1.PersistentVolumeClaim{{
				ObjectMeta: metav1.ObjectMeta{Name: "data"},
				Spec:       v1.PersistentVolumeClaimSpec{Resources: v1.VolumeResourceRequirements{Requests: v1.ResourceList{v1.ResourceStorage: resource.MustParse("2Gi")}}},
			}, {ObjectMeta: metav1.ObjectMeta{}}}
			manifest.Platform.ContainerV2s[0].VolumeMounts = []v1.VolumeMount{{Name: "data", MountPath: "/data"}}
			objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{
				"replicas": 3, "PVC_NAME": "external-data",
				"global": map[string]interface{}{"cluster": map[string]interface{}{"storageClassName": "fast", "storageSize": "5Gi", "accessModes": "ReadWriteOnce"}},
			})
			workloads := contractObjectsOfKind(objects, kind)
			if len(workloads) != 1 {
				t.Fatalf("%s count = %d", kind, len(workloads))
			}
			object := workloads[0]
			if _, found := object.GetAnnotations()["sysrunc.io/rootfs-disk-volume"]; found {
				t.Fatal("workload without rootfs must not infer a system disk from its PVCs")
			}
			if object.GetAnnotations()["w7panel.com/group-name"] != "isolated.contract" {
				t.Fatalf("%s must join the root release group", kind)
			}
			if len(contractObjectsOfKind(objects, "PersistentVolumeClaim")) != 0 {
				t.Fatal("must not create standalone PVCs")
			}
			if _, exists, _ := unstructured.NestedFieldNoCopy(object.Object, "spec", "replicas"); exists == (kind == "DaemonSet") {
				t.Fatalf("replicas presence inconsistent for %s", kind)
			}
			data, _ := object.MarshalJSON()
			var pod v1.PodTemplateSpec
			switch kind {
			case "Deployment":
				var workload appsv1.Deployment
				if err := yaml.Unmarshal(data, &workload); err != nil {
					t.Fatal(err)
				}
				if *workload.Spec.Replicas != 3 || workload.Spec.Strategy.Type != appsv1.RecreateDeploymentStrategyType {
					t.Fatalf("deployment spec = %+v", workload.Spec)
				}
				pod = workload.Spec.Template
			case "DaemonSet":
				var workload appsv1.DaemonSet
				if err := yaml.Unmarshal(data, &workload); err != nil {
					t.Fatal(err)
				}
				if workload.Spec.UpdateStrategy.Type != appsv1.OnDeleteDaemonSetStrategyType {
					t.Fatalf("strategy = %+v", workload.Spec.UpdateStrategy)
				}
				pod = workload.Spec.Template
			case "StatefulSet":
				var workload appsv1.StatefulSet
				if err := yaml.Unmarshal(data, &workload); err != nil {
					t.Fatal(err)
				}
				if workload.Spec.ServiceName == "" || workload.Spec.UpdateStrategy.Type != appsv1.OnDeleteStatefulSetStrategyType {
					t.Fatalf("stateful spec = %+v", workload.Spec)
				}
				if len(workload.Spec.VolumeClaimTemplates) != 1 {
					t.Fatalf("claims = %+v", workload.Spec.VolumeClaimTemplates)
				}
				claim := workload.Spec.VolumeClaimTemplates[0]
				if claim.Name != "data" || claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName != "fast" || claim.Spec.Resources.Requests.Storage().Cmp(resource.MustParse("5Gi")) != 0 {
					t.Fatalf("claim = %+v", claim)
				}
				if len(claim.Spec.AccessModes) != 1 || claim.Spec.AccessModes[0] != v1.ReadWriteOnce {
					t.Fatalf("access modes = %v", claim.Spec.AccessModes)
				}
				pod = workload.Spec.Template
			}
			volumes := map[string]v1.Volume{}
			for _, volume := range pod.Spec.Volumes {
				volumes[volume.Name] = volume
			}
			if kind == "StatefulSet" {
				if _, exists := volumes["data"]; exists {
					t.Fatal("claim template volume duplicated in Pod volumes")
				}
			} else if volumes["data"].PersistentVolumeClaim == nil || volumes["data"].PersistentVolumeClaim.ClaimName != "external-data" {
				t.Fatalf("external PVC = %+v", volumes["data"])
			}
			if volumes["shared"].PersistentVolumeClaim == nil || volumes["shared"].PersistentVolumeClaim.ClaimName != "shared-existing" || volumes["scratch"].EmptyDir == nil {
				t.Fatalf("other volumes changed: %+v", volumes)
			}
		})
	}
}

func TestGeneratedPodPreservesInitContainersAndParameterValues(t *testing.T) {
	manifest := contractManifest()
	manifest.Platform.ContainerV2s = append(manifest.Platform.ContainerV2s, commonlogic.ContainerV2{
		Name: "prepare", Image: "example.invalid/init:1", IsInitContainer: true,
		Command: []string{"sh", "-c"}, Args: []string{"echo ready"}, WorkingDir: "/work",
		Env: []v1.EnvVar{{Name: "STATIC", Value: "fixed"}},
	})
	manifest.Platform.StartParams = []commonlogic.StartParams{{Name: "MESSAGE", ValuesText: "default"}, {Name: "ZERO", ValuesText: "0"}}
	objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{"MESSAGE": "true: # keep as text"})
	workloads := contractObjectsOfKind(objects, "Deployment")
	if len(workloads) != 1 {
		t.Fatalf("workloads = %d", len(workloads))
	}
	data, _ := workloads[0].MarshalJSON()
	var workload appsv1.Deployment
	if err := yaml.Unmarshal(data, &workload); err != nil {
		t.Fatal(err)
	}
	pod := workload.Spec.Template.Spec
	if len(pod.Containers) != 1 || len(pod.InitContainers) != 1 || pod.InitContainers[0].Name != "prepare" {
		t.Fatalf("container separation: %+v", pod)
	}
	if pod.InitContainers[0].WorkingDir != "/work" || len(pod.InitContainers[0].Args) != 1 || pod.InitContainers[0].Args[0] != "echo ready" {
		t.Fatalf("init settings: %+v", pod.InitContainers[0])
	}
	for _, container := range []v1.Container{pod.Containers[0], pod.InitContainers[0]} {
		env := map[string]string{}
		for _, item := range container.Env {
			env[item.Name] = item.Value
		}
		if env["MESSAGE"] != "true: # keep as text" || env["ZERO"] != "0" {
			t.Fatalf("%s env = %+v", container.Name, env)
		}
	}
	if pod.InitContainers[0].Env[0].Value != "fixed" {
		t.Fatal("init static environment lost")
	}
}

func TestGeneratedChartWithoutPortsDoesNotCreateServices(t *testing.T) {
	manifest := contractManifest()
	manifest.Platform.ContainerV2s[0].Ports = nil
	objects := renderContractChart(t, packContractChart(t, manifest), nil)
	if len(contractObjectsOfKind(objects, "Service")) != 0 {
		t.Fatal("portless application generated Service")
	}
	if len(contractObjectsOfKind(objects, "Deployment")) != 1 {
		t.Fatal("portless workload missing")
	}
}

func writeContractFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func legacyJobTemplate(t *testing.T, chart, file string) {
	t.Helper()
	path := filepath.Join(chart, "templates", file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if file == "container-build-image.yaml" {
		raw = bytes.Replace(raw, []byte("  annotations:\n"), nil, 1)
	}
	raw = bytes.Replace(raw, []byte("    w7panel.com/skip-appgroup-scheduling: \"true\"\n"), nil, 1)
	start := bytes.Index(raw, []byte("      {{- $jobPodAnnotations :="))
	legacy := `      {{- $jobPodAnnotations := omit ($root.Values.podAnnotations | default dict) "sysrunc.io/rootfs-rw-layer" }}
      {{- if $jobPodAnnotations }}
      annotations:
        {{- toYaml $jobPodAnnotations | nindent 8 }}
      {{- end }}`
	if file == "shell-job.yaml" {
		start = bytes.Index(raw, []byte("      {{- $podAnnotations :="))
		legacy = `      {{- $podAnnotations := include "w7panel.jobPodAnnotations" $root }}
      {{- if $podAnnotations }}
      annotations:
        {{- $podAnnotations | nindent 8 }}
      {{- end }}`
	}
	end := bytes.Index(raw, []byte("\n    spec:\n"))
	if start < 0 || end < start {
		t.Fatalf("missing generated Job Pod template in %s", file)
	}
	if err := os.WriteFile(path, []byte(string(raw[:start])+legacy+string(raw[end:])), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestInstallBuildJobStaysOutsideScheduling(t *testing.T) {
	path := packContractChart(t, contractManifest())
	overrides := map[string]interface{}{
		"podAnnotations": map[string]string{"w7panel.com/group-name": "inherited", "sysrunc.io/rootfs-rw-layer": "[]"},
		"containers": []interface{}{map[string]interface{}{
			"name": "web", "image": map[string]interface{}{"repository": "example.invalid/web", "tag": "1.2.3"},
			"buildImageJobs": []interface{}{map[string]interface{}{
				"identifie": "web", "zipUrl": "https://example.invalid/web.zip",
				"dockerFilePath": "Dockerfile", "buildImageName": "example.invalid/web:1.2.3",
			}},
		}},
	}
	for _, mode := range []string{"original", "legacy download", "download again"} {
		if mode == "legacy download" {
			legacyJobTemplate(t, path, "container-build-image.yaml")
		}
		if mode != "original" {
			if err := migrateResourceTemplate(filepath.Join(path, "templates"), "container-build-image.yaml", "contract-app"); err != nil {
				t.Fatal(err)
			}
		}
		jobs := contractObjectsOfKind(renderContractChart(t, path, overrides), "Job")
		if len(jobs) != 1 {
			t.Fatalf("expected one build Job, got %d", len(jobs))
		}
		job := jobs[0]
		if _, found, err := unstructured.NestedString(job.Object, "spec", "template", "metadata", "annotations", "sysrunc.io/rootfs-rw-layer"); err != nil || found {
			t.Fatalf("%s: unexpected build Pod rootfs annotation, err: %v", mode, err)
		}
		labels, _, err := unstructured.NestedStringMap(job.Object, "spec", "template", "metadata", "labels")
		for _, key := range []string{"group", "w7.cc/group-name", "w7panel.com/group-name"} {
			if labels[key] != "isolated.contract" || job.GetLabels()[key] != "isolated.contract" {
				t.Errorf("%s: build Job and Pod must share the group label %s", mode, key)
			}
		}
		if err != nil || labels["w7panel.com/job-source"] != "appgroup" ||
			job.GetAnnotations()["w7panel.com/group-name"] != "" || job.GetAnnotations()["w7panel.com/skip-appgroup-scheduling"] != "true" {
			t.Fatalf("%s: invalid build metadata: %v %v %v %v", mode, job.GetLabels(), job.GetAnnotations(), labels, err)
		}
		if value, _, err := unstructured.NestedString(job.Object, "spec", "template", "metadata", "annotations", "w7panel.com/skip-appgroup-scheduling"); err != nil || value != "true" {
			t.Fatalf("%s: build Pod missing scheduling opt-out: %q, err %v", mode, value, err)
		}
		if value, _, err := unstructured.NestedString(job.Object, "spec", "template", "metadata", "annotations", "w7panel.com/group-name"); err != nil || value != "" {
			t.Fatalf("%s: unexpected build Pod scheduling annotation: %q, err %v", mode, value, err)
		}
	}
}

func TestGeneratedApplicationResourceGroups(t *testing.T) {
	manifest := contractManifest()
	manifest.Web.Url = "https://example.invalid/web.zip"
	manifest.Bindings = []commonlogic.Bindings{{Name: "founder", LoadMode: "static_hosting", BackendConfig: commonlogic.BackendConfig{
		Type: "internal", BackendUrl: manifest.Application.Identifie, BackendPort: 8080, FrontendProps: map[string]string{"group": "stale"},
	}}}
	manifest.Platform.ContainerV2s[0].Ports[0].HostPort = 30080
	manifest.Platform.StartParams = []commonlogic.StartParams{{Name: "DOMAIN_URL", ValuesText: "%DOMAIN_URL%"}}
	chart := packContractChart(t, manifest)
	// Exercise the generated Site without fetching its remote sidecar.
	manifest.Application.RegisterSite = true
	if err := (&HelmPack{}).generateRegisterSiteJobTemplate(filepath.Join(chart, "templates"), manifest); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "app.tgz")
	if err := function.ZipHelmChart(chart, archive); err != nil {
		t.Fatal(err)
	}
	download, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(manifest, nil))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"DOMAIN_URL": "contract.example.test", "global": map[string]any{"panel": map[string]any{"userName": "demo"}}}
	for _, tc := range []struct{ namespace, group string }{{"default", "contract"}, {"team", "team.contract"}} {
		t.Run(tc.namespace, func(t *testing.T) {
			objects := renderContractChart(t, download, values, "--namespace", tc.namespace)
			for kind, count := range map[string]int{"Service": 2, "Ingress": 1, "Deployment": 1, "MicroApp": 1, "Site": 1} {
				items := contractObjectsOfKind(objects, kind)
				if len(items) != count {
					t.Fatalf("%s count=%d, want %d", kind, len(items), count)
				}
				for _, item := range items {
					labels := item.GetLabels()
					if labels["w7panel.com/group-name"] != tc.group || labels["w7.cc/group-name"] != tc.group {
						t.Errorf("%s %s: invalid labels %v", kind, item.GetName(), labels)
					}
					switch kind {
					case "Ingress":
						if labels["group"] != tc.group {
							t.Error("legacy Ingress group mismatch")
						}
					case "Service":
						if item.GetName() == "contract-contract-app" && item.GetAnnotations()["meta.helm.sh/release-name"] != "contract" {
							t.Error("Helm release name changed")
						}
						if selector, _, _ := unstructured.NestedStringMap(item.Object, "spec", "selector"); len(selector) != 1 || selector["app"] != "contract-contract-app" {
							t.Errorf("service selector changed: %v", selector)
						}
					case "MicroApp":
						props, _, _ := unstructured.NestedStringMap(item.Object, "spec", "config-v2", "props", "roleConfig", "founder", "frontend_props")
						if item.GetName() != "contract" || props["group"] != tc.group || props["url"] != "/panel-api/v1/microapp/contract/proxy" {
							t.Errorf("MicroApp props=%v", props)
						}
					case "Site":
						target, _, _ := unstructured.NestedStringMap(item.Object, "spec", "target")
						if item.GetName() != "contract" || target["name"] != tc.group || target["namespace"] != tc.namespace {
							t.Errorf("Site target=%v", target)
						}
					}
				}
			}
		})
	}
}
