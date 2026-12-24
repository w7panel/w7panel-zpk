package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

func TestInstallResourceLimitsOverrideContainerResources(t *testing.T) {
	for _, tc := range []struct {
		name         string
		kinds        []string
		values       map[string]interface{}
		want         map[v1.ResourceName]string
		onlyDeclared bool
	}{
		{"legacy resources", nil, nil, map[v1.ResourceName]string{v1.ResourceCPU: "1", v1.ResourceMemory: "1Gi", "nvidia.com/gpu": "2"}, false},
		{"all unlimited without other resources", []string{"cpu", "memory", "gpu"}, nil, nil, true},
		{"all unlimited", []string{"cpu", "memory", "gpu"}, nil, nil, false},
		{"only cpu unlimited", []string{"cpu"}, nil, map[v1.ResourceName]string{v1.ResourceMemory: "1Gi", "nvidia.com/gpu": "2"}, false},
		{"only cpu limited", []string{"cpu"}, map[string]interface{}{"RESOURCE_cpu": "2"}, map[v1.ResourceName]string{v1.ResourceCPU: "2", v1.ResourceMemory: "1Gi", "nvidia.com/gpu": "2"}, false},
		{"mixed limits", []string{"cpu", "memory", "gpu"}, map[string]interface{}{"RESOURCE_cpu": "2", "RESOURCE_gpu": "1"}, map[v1.ResourceName]string{v1.ResourceCPU: "2", "nvidia.com/gpu": "1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := contractManifest()
			limits := v1.ResourceList{v1.ResourceCPU: resource.MustParse("1"), v1.ResourceMemory: resource.MustParse("1Gi"), "nvidia.com/gpu": resource.MustParse("2"), v1.ResourceEphemeralStorage: resource.MustParse("3Gi")}
			if tc.onlyDeclared {
				delete(limits, v1.ResourceEphemeralStorage)
			}
			manifest.Platform.ContainerV2s[0].Resources = v1.ResourceRequirements{Limits: limits.DeepCopy(), Requests: limits.DeepCopy()}
			init := manifest.Platform.ContainerV2s[0]
			init.Name, init.IsInitContainer = "setup", true
			manifest.Platform.ContainerV2s = append(manifest.Platform.ContainerV2s, init)
			for _, kind := range tc.kinds {
				manifest.Platform.StartParams = append(manifest.Platform.StartParams, commonlogic.StartParams{Name: "RESOURCE_" + kind, Type: "resource-" + kind, ValuesText: "99"})
			}
			chart := packContractChart(t, manifest)
			// Fresh charts intentionally omit manifest resources. Exercise existing
			// container values too, as supplied by installation overrides.
			data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]interface{}
			if err := yaml.Unmarshal(data, &values); err != nil {
				t.Fatal(err)
			}
			resources, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&manifest.Platform.ContainerV2s[0].Resources)
			if err != nil {
				t.Fatal(err)
			}
			for _, container := range values["containers"].([]interface{}) {
				container.(map[string]interface{})["resources"] = resources
			}
			overrides := map[string]interface{}{"containers": values["containers"]}
			for key, value := range tc.values {
				overrides[key] = value
			}
			objects := renderContractChart(t, chart, overrides, "--kube-version", "1.34.0")
			workloads := contractObjectsOfKind(objects, "Deployment")
			if len(workloads) != 1 {
				t.Fatalf("deployments = %d", len(workloads))
			}
			var workload appsv1.Deployment
			if err := runtime.DefaultUnstructuredConverter.FromUnstructured(workloads[0].Object, &workload); err != nil {
				t.Fatal(err)
			}
			if group := workload.Labels["w7panel.com/group-name"]; group == "" || workload.Annotations["w7panel.com/group-name"] != group {
				t.Fatalf("workload missing scheduling group: %v", workload.Annotations)
			}
			got := workload.Spec.Template.Spec.Containers[0].Resources
			pod := workload.Spec.Template.Spec.Resources
			if pod != nil && len(pod.Limits) == 0 {
				t.Fatal("unexpected empty Pod resources")
			}
			for _, key := range []v1.ResourceName{v1.ResourceCPU, v1.ResourceMemory, "nvidia.com/gpu", v1.ResourceEphemeralStorage} {
				want := tc.want[key]
				if key == v1.ResourceCPU || key == v1.ResourceMemory {
					raw, configured := tc.values["RESOURCE_"+string(key)]
					if configured {
						if pod == nil {
							t.Fatal("missing Pod resources")
						}
						value := pod.Limits[key]
						if value.Cmp(resource.MustParse(raw.(string))) != 0 {
							t.Errorf("unexpected Pod %s limit %s", key, value.String())
						}
						want = ""
					} else if pod != nil {
						if _, ok := pod.Limits[key]; ok {
							t.Errorf("undeclared Pod limit %s", key)
						}
					}
				}
				if key == v1.ResourceEphemeralStorage && !tc.onlyDeclared {
					want = "3Gi"
				}
				quantity, exists := got.Limits[key]
				if want == "" {
					if exists {
						t.Errorf("unlimited %s retains limit %s", key, quantity.String())
					}
					if q, ok := got.Requests[key]; ok {
						t.Errorf("unlimited %s retains request %s", key, q.String())
					}
				} else if !exists || quantity.Cmp(resource.MustParse(want)) != 0 {
					t.Errorf("limit %s = %s, want %s", key, quantity.String(), want)
				}
				if key == "nvidia.com/gpu" && want != "" {
					q := got.Requests[key]
					if q.Cmp(resource.MustParse(want)) != 0 {
						t.Errorf("GPU request = %s, want %s", q.String(), want)
					}
				}
			}
			if len(workload.Spec.Template.Spec.InitContainers) != 1 {
				t.Fatal("init container missing")
			}
			for key, want := range limits {
				got := workload.Spec.Template.Spec.InitContainers[0].Resources
				limit, request := got.Limits[key], got.Requests[key]
				if _, configured := tc.values["RESOURCE_"+string(key)]; configured {
					if !limit.IsZero() || !request.IsZero() {
						t.Errorf("init retains Pod-managed resource %s", key)
					}
					continue
				}
				if limit.Cmp(want) != 0 || request.Cmp(want) != 0 {
					t.Errorf("init resource %s changed", key)
				}
			}
		})
	}
}

func TestInstallResourceJobMembership(t *testing.T) {
	manifest := contractManifest()
	manifest.Platform.Shells = []commonlogic.Shell{
		{Type: "post-install", Container: "web", Shell: "echo init"},
		{Type: "custom", Container: "web", Shell: "echo run"},
	}
	chart := packContractChart(t, manifest)
	for _, mode := range []string{"original", "legacy download", "download again"} {
		if mode == "legacy download" {
			legacyJobTemplate(t, chart, "shell-job.yaml")
		}
		if mode != "original" {
			if err := migrateResourceTemplate(filepath.Join(chart, "templates"), "shell-job.yaml", manifest.Application.Identifie); err != nil {
				t.Fatal(err)
			}
		}
		overrides := map[string]interface{}{"podAnnotations": map[string]string{"w7panel.com/group-name": "inherited"}}
		jobs := contractObjectsOfKind(renderContractChart(t, chart, overrides), "Job")
		if len(jobs) != 2 {
			t.Fatalf("%s: jobs = %d", mode, len(jobs))
		}
		custom := 0
		for _, job := range jobs {
			annotations := job.GetAnnotations()
			group := annotations["w7panel.com/group-name"]
			skip := annotations["w7panel.com/skip-appgroup-scheduling"]
			podSkip, _, err := unstructured.NestedString(job.Object, "spec", "template", "metadata", "annotations", "w7panel.com/skip-appgroup-scheduling")
			if err != nil || podSkip != skip {
				t.Fatalf("%s: unexpected Job/Pod scheduling markers: %q %q %v", mode, skip, podSkip, err)
			}
			if annotations["addon.w7panel.com/custom-hook"] == "true" {
				custom++
				if group != "isolated.contract" || skip != "" {
					t.Errorf("%s: custom Job group = %q", mode, group)
				}
			} else if annotations["helm.sh/hook"] != "post-install" || group != "" || skip != "true" {
				t.Errorf("%s: unexpected hook membership: %v", mode, annotations)
			} else if podGroup, _, err := unstructured.NestedString(job.Object, "spec", "template", "metadata", "annotations", "w7panel.com/group-name"); err != nil || podGroup != "" {
				t.Errorf("%s: unexpected hook Pod group: %q %v", mode, podGroup, err)
			}
		}
		if custom != 1 {
			t.Fatalf("%s: custom jobs = %d", mode, custom)
		}
	}
}

func TestInstallResourcePodBudget(t *testing.T) {
	for _, tc := range []struct {
		kind                   string
		replicas               int
		cpu, memory, bandwidth string
	}{
		{"Deployment", 2, "500m", "1Gi", "5M"},
		{"StatefulSet", 3, "333m", "715827882", "3333333"},
		{"Deployment", 0, "1", "2Gi", "10M"},
		{"DaemonSet", 4, "1", "2Gi", "10M"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			manifest := contractManifest()
			manifest.Platform.Workload.Type = tc.kind
			main := &manifest.Platform.ContainerV2s[0]
			main.Resources.Limits = v1.ResourceList{"cpu": resource.MustParse("250m"), "memory": resource.MustParse("128Mi")}
			sidecar, init := *main, *main
			sidecar.Name, init.Name, init.IsInitContainer = "sidecar", "init", true
			manifest.Platform.ContainerV2s = append(manifest.Platform.ContainerV2s, sidecar, init)
			manifest.Platform.Shells = []commonlogic.Shell{{Type: "custom", Container: "web", Shell: "echo run"}}
			for _, k := range []string{"cpu", "memory", "bandwidth", "gpu"} {
				manifest.Platform.StartParams = append(manifest.Platform.StartParams, commonlogic.StartParams{Name: "RESOURCE_" + k, Type: "resource-" + k})
			}
			chart := packContractChart(t, manifest)
			values := map[string]interface{}{"replicas": tc.replicas, "RESOURCE_cpu": "1", "RESOURCE_memory": "2048", "RESOURCE_bandwidth": "10", "RESOURCE_gpu": "1"}
			objects := renderContractChart(t, chart, values, "--kube-version", "1.34.0")
			template := func(kind string) v1.PodTemplateSpec {
				t.Helper()
				items := contractObjectsOfKind(objects, kind)
				if len(items) != 1 {
					t.Fatalf("expected one %s, got %d", kind, len(items))
				}
				raw, _, err := unstructured.NestedMap(items[0].Object, "spec", "template")
				if err != nil {
					t.Fatal(err)
				}
				var pod v1.PodTemplateSpec
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &pod); err != nil {
					t.Fatal(err)
				}
				return pod
			}
			pod := template(tc.kind)
			if pod.Spec.Resources == nil || len(pod.Spec.Resources.Limits) != 2 ||
				pod.Spec.Resources.Limits.Cpu().Cmp(resource.MustParse(tc.cpu)) != 0 ||
				pod.Spec.Resources.Limits.Memory().Cmp(resource.MustParse(tc.memory)) != 0 {
				t.Fatalf("unexpected Pod limits: %v", pod.Spec.Resources)
			}
			for _, direction := range []string{"ingress", "egress"} {
				if got := pod.Annotations["kubernetes.io/"+direction+"-bandwidth"]; got != tc.bandwidth {
					t.Fatalf("%s bandwidth = %q, want %q", direction, got, tc.bandwidth)
				}
			}
			if len(pod.Spec.Containers) != 2 || len(pod.Spec.InitContainers) != 1 {
				t.Fatal("missing container or initContainer")
			}
			for _, c := range append(pod.Spec.Containers, pod.Spec.InitContainers...) {
				for _, key := range []v1.ResourceName{"cpu", "memory"} {
					if _, ok := c.Resources.Limits[key]; ok {
						t.Fatalf("%s duplicates Pod limit %s", c.Name, key)
					}
				}
			}
			gpu := pod.Spec.Containers[0].Resources.Limits["nvidia.com/gpu"]
			if gpu.Value() != 1 {
				t.Fatalf("GPU must remain a container limit: %v", pod.Spec.Containers[0].Resources)
			}
			job := template("Job")
			if job.Spec.Resources != nil || job.Spec.Containers[0].Resources.Limits.Cpu().MilliValue() != 250 ||
				job.Spec.Containers[0].Resources.Limits.Memory().Cmp(resource.MustParse("128Mi")) != 0 ||
				job.Annotations["kubernetes.io/ingress-bandwidth"] != "" {
				t.Fatal("business Job must keep its own resources")
			}
		})
	}
}

func TestInstallResourceDownloadUpgrade(t *testing.T) {
	manifest := contractManifest()
	manifest.Platform.StartParams = []commonlogic.StartParams{{Name: "RESOURCE_cpu", Type: "resource-cpu"}}
	chart := packContractChart(t, manifest)
	dir := filepath.Join(chart, "templates")
	// 模拟已经包含旧资源参数函数的生成型 Chart。
	for _, file := range []string{"_helpers.tpl", "workload.yaml"} {
		path := filepath.Join(dir, file)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		legacy := string(original)
		if file == "_helpers.tpl" {
			prefix, _, found := strings.Cut(legacy, `{{- define "common.installResourceLimits" -}}`)
			if !found {
				t.Fatal("missing resource helper")
			}
			legacy = prefix + `{{- define "common.installResourceLimits" -}}{{- dict "containers" (dict) "bandwidth" "" | toJson -}}{{- end -}}`
		} else {
			legacy = strings.Replace(legacy, `      {{- with $resourceLimits.podLimits }}
      resources:
        limits: {{- toYaml . | nindent 10 }}
      {{- end }}
`, "", 1)
			index := strings.LastIndex(legacy, "{{- with (get $resourceLimits.containers .name) }}")
			if index < 0 {
				t.Fatal("missing init container")
			}
			legacy = legacy[:index] + strings.Replace(legacy[index:], "{{- with (get $resourceLimits.containers .name) }}", "{{- with .resources }}", 1)
		}
		if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := migrateResourceTemplate(dir, file, manifest.Application.Identifie); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, path, original)
		}
	}
	objects := renderContractChart(t, chart, map[string]interface{}{"replicas": 2, "RESOURCE_cpu": "1"}, "--kube-version", "1.34.0")
	web := contractObjectsOfKind(objects, "Deployment")[0]
	cpu, _, err := unstructured.NestedString(web.Object, "spec", "template", "spec", "resources", "limits", "cpu")
	if err != nil || cpu != "500m" {
		t.Fatalf("downloaded Pod CPU = %q, err %v", cpu, err)
	}
}
