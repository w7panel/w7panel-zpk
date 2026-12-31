package helm

import (
	"path/filepath"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestShellJobsShareApplicationGroup(t *testing.T) {
	const groupKey = "w7panel.com/group-name"
	const skipKey = "w7panel.com/skip-appgroup-scheduling"
	root, child := contractManifest(), contractManifest()
	child.Application.Identifie = "worker"
	child.Platform.BaseInfo.Identifie = "worker"
	child.Platform.Shells = []commonlogic.Shell{
		{Type: "custom", Shell: "echo manual"},
		{Type: "post-install", Shell: "echo install"},
	}
	dir := t.TempDir()
	if err := PackManifestToHelm(root, []*commonlogic.Manifest{&child}, dir, false, ""); err != nil {
		t.Fatal(err)
	}
	chart := filepath.Join(dir, root.Application.Identifie)
	for _, tc := range []struct{ namespace, group string }{{"default", "contract"}, {"isolated", "isolated.contract"}} {
		t.Run(tc.namespace, func(t *testing.T) {
			objects := renderContractChart(t, chart, map[string]any{
				"worker": map[string]any{"podAnnotations": map[string]string{groupKey: "other", skipKey: "true", "sysrunc.io/rootfs-rw-layer": "[]"}},
			}, "--namespace", tc.namespace)
			workloads := contractObjectsOfKind(objects, "Deployment")
			jobs := contractObjectsOfKind(objects, "Job")
			if len(workloads) != 2 || len(jobs) != 2 || len(contractObjectsOfKind(objects, "CronJob")) != 0 {
				t.Fatal("expected parent and child workloads with two ordinary script Jobs")
			}
			for _, workload := range workloads {
				if workload.GetAnnotations()[groupKey] != tc.group || workload.GetLabels()[groupKey] != tc.group {
					t.Errorf("unexpected AppGroup for %s", workload.GetName())
				}
			}
			for _, object := range jobs {
				var job batchv1.Job
				if err := runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &job); err != nil {
					t.Fatal(err)
				}
				pod := job.Spec.Template
				if _, ok := pod.Annotations["sysrunc.io/rootfs-rw-layer"]; ok {
					t.Errorf("shell Job inherited rootfs annotation: %v", pod.Annotations)
				}
				for _, labels := range []map[string]string{job.Labels, pod.Labels} {
					if labels[groupKey] != tc.group || labels["w7.cc/group-name"] != tc.group {
						t.Errorf("unexpected script group labels: %v", labels)
					}
				}
				if _, ok := object.Object["spec"].(map[string]any)["concurrencyPolicy"]; ok {
					t.Error("Job must not have CronJob concurrencyPolicy")
				}
				if pod.Spec.Affinity == nil || pod.Spec.Affinity.PodAffinity == nil {
					t.Fatal("missing application affinity")
				}
				terms := pod.Spec.Affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution
				if len(terms) != 1 || terms[0].LabelSelector == nil {
					t.Fatalf("missing affinity selector: %+v", terms)
				}
				rules := terms[0].LabelSelector.MatchExpressions
				if len(rules) != 2 || rules[0].Key != groupKey || len(rules[0].Values) != 1 || rules[0].Values[0] != tc.group {
					t.Fatalf("affinity does not match application group: %+v", terms)
				}
				if job.Annotations["helm.sh/hook"] == "post-install" {
					if job.Annotations[groupKey] != "" || job.Annotations[skipKey] != "true" || pod.Annotations[skipKey] != "true" {
						t.Errorf("lifecycle Job should skip scheduling: %v", job.Annotations)
					}
				} else if job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[groupKey] != tc.group ||
					job.Annotations[skipKey] != "" || pod.Annotations[skipKey] != "" || pod.Annotations[groupKey] == "other" {
					t.Errorf("manual Job must be suspended in the application group: %v", job.Annotations)
				}
			}
		})
	}
}

func TestBuildShellJobValuesMapsLifecycleHooksAndWeights(t *testing.T) {
	packer := &HelmPack{}
	jobs := packer.buildShellJobValues([]commonlogic.Shell{
		{Type: "pre-install,pre-upgrade"},
		{Type: "pre-install"},
		{Type: "post-install"},
		{Type: "pre-upgrade"},
		{Type: "post-upgrade"},
		{Type: "pre-delete"},
		{Type: "post-delete"},
		{Type: internalPostDeleteShellType},
		{Type: internalFinalPostDeleteShellType},
		{Type: "custom"},
	})

	wantHooks := []string{
		"pre-install,pre-upgrade",
		"pre-install",
		"post-install",
		"pre-upgrade",
		"post-upgrade",
		"pre-delete",
		"post-delete",
		"post-delete",
		"post-delete",
		"custom",
	}
	wantWeights := []int{-6, -7, -3, -7, -3, -7, -1, -2, 0, 0}
	if len(jobs) != len(wantHooks) {
		t.Fatalf("jobs length = %d, want %d", len(jobs), len(wantHooks))
	}
	for index, want := range wantWeights {
		if got := jobs[index]["type"]; got != wantHooks[index] {
			t.Errorf("job %d hook = %v, want %q", index, got, wantHooks[index])
		}
		if got := jobs[index]["weight"]; got != want {
			t.Errorf("job %d weight = %v, want %d", index, got, want)
		}
	}
}
