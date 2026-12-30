package helm

import (
	"path/filepath"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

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

func TestInstallResourceWorkloadIgnoresManifestLimits(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		replicas int
	}{
		{"Deployment", 2},
		{"StatefulSet", 3},
		{"Deployment", 0},
		{"DaemonSet", 4},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			manifest := contractManifest()
			manifest.Platform.Workload.Type = tc.kind
			main := &manifest.Platform.ContainerV2s[0]
			main.Resources.Limits = v1.ResourceList{"cpu": resource.MustParse("250m"), "memory": resource.MustParse("128Mi"), "nvidia.com/gpu": resource.MustParse("1")}
			main.Resources.Requests = v1.ResourceList{"cpu": resource.MustParse("100m"), "memory": resource.MustParse("64Mi")}
			sidecar, init := *main, *main
			sidecar.Name, init.Name, init.IsInitContainer = "sidecar", "init", true
			manifest.Platform.ContainerV2s = append(manifest.Platform.ContainerV2s, sidecar, init)
			manifest.Platform.Shells = []commonlogic.Shell{{Type: "custom", Container: "web", Shell: "echo run"}}
			chart := packContractChart(t, manifest)
			for _, c := range manifest.Platform.ContainerV2s {
				gpu := c.Resources.Limits["nvidia.com/gpu"]
				if c.Resources.Limits.Cpu().MilliValue() != 250 || c.Resources.Limits.Memory().Cmp(resource.MustParse("128Mi")) != 0 ||
					gpu.CmpInt64(1) != 0 || c.Resources.Requests.Cpu().MilliValue() != 100 || c.Resources.Requests.Memory().Cmp(resource.MustParse("64Mi")) != 0 {
					t.Fatalf("packing modified manifest resources for %s: %v", c.Name, c.Resources)
				}
			}
			values := map[string]interface{}{"replicas": tc.replicas}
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
			if pod.Spec.Resources != nil || pod.Annotations["kubernetes.io/ingress-bandwidth"] != "" || pod.Annotations["kubernetes.io/egress-bandwidth"] != "" {
				t.Fatal("unexpected installation limits")
			}
			if len(pod.Spec.Containers) != 2 || len(pod.Spec.InitContainers) != 1 {
				t.Fatal("missing container or initContainer")
			}
			for _, c := range append(pod.Spec.Containers, pod.Spec.InitContainers...) {
				if len(c.Resources.Limits) != 0 || len(c.Resources.Requests) != 0 {
					t.Fatalf("manifest resources leaked into %s container %s: %v", tc.kind, c.Name, c.Resources)
				}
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

func TestInstallResourceDefaultUnrestricted(t *testing.T) {
	chart := packContractChart(t, contractManifest())
	objects := renderContractChart(t, chart, map[string]interface{}{"replicas": 2})
	web := contractObjectsOfKind(objects, "Deployment")[0]
	spec, _, err := unstructured.NestedMap(web.Object, "spec", "template", "spec")
	if err != nil {
		t.Fatal(err)
	}
	var pod v1.PodSpec
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(spec, &pod); err != nil {
		t.Fatal(err)
	}
	if pod.Resources != nil || len(pod.Containers[0].Resources.Limits) != 0 || len(pod.Containers[0].Resources.Requests) != 0 {
		t.Fatal("unconfigured workload must not receive defaults")
	}
}
