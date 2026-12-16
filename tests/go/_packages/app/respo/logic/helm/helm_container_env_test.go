package helm

import (
	"reflect"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestContainerEnvTemplatesRenderAcrossWorkloadAndJobs(t *testing.T) {
	manifest := contractManifest()
	env := []v1.EnvVar{
		{Name: "PANEL_URL", Value: "{{ .Values.global.panel.panelUrl }}"},
		{Name: "CONTEXT", Value: "{{ .Release.Namespace }}/{{ .Chart.Name }}"},
		{Name: "QUOTED", Value: "{{ .Values.message }}"},
		{Name: "LITERAL", Value: "00123\n${HOME} $(command) : \"quoted\""},
		{Name: "EMPTY", Value: ""},
		{Name: "SECRET", ValueFrom: &v1.EnvVarSource{SecretKeyRef: &v1.SecretKeySelector{
			LocalObjectReference: v1.LocalObjectReference{Name: "literal-{{ .Release.Name }}"}, Key: "token",
		}}},
	}
	manifest.Platform.ContainerV2s[0].Env = env
	manifest.Platform.ContainerV2s = append(manifest.Platform.ContainerV2s, commonlogic.ContainerV2{
		Name: "prepare", Image: "example.invalid/init:latest", IsInitContainer: true, Env: env,
	})
	manifest.Platform.Shells = []commonlogic.Shell{{Type: "post-install", Container: "web", Shell: "echo ready"}}
	manifest.Platform.StartParams = []commonlogic.StartParams{{Name: "FEATURES", ValuesText: "read,write"}}
	objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{
		"global":  map[string]interface{}{"panel": map[string]interface{}{"panelUrl": "https://panel.example.com/path?a=1&b=2"}},
		"message": "first\nsecond: \"quoted\"\\tail",
	})
	want := append([]v1.EnvVar(nil), env...)
	want[0].Value = "https://panel.example.com/path?a=1&b=2"
	want[1].Value = "isolated/contract-app"
	want[2].Value = "first\nsecond: \"quoted\"\\tail"
	want = append(want, v1.EnvVar{Name: "FEATURES", Value: "read,write"})
	checked := 0
	for _, kind := range []string{"Deployment", "Job"} {
		resources := contractObjectsOfKind(objects, kind)
		if len(resources) != 1 {
			t.Fatalf("%s count = %d, want 1", kind, len(resources))
		}
		for _, field := range []string{"containers", "initContainers"} {
			containers, _, err := unstructured.NestedSlice(resources[0].Object, "spec", "template", "spec", field)
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range containers {
				data, err := yaml.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
				var container v1.Container
				if err := yaml.Unmarshal(data, &container); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(container.Env, want) {
					t.Errorf("%s/%s env = %#v, want %#v", kind, container.Name, container.Env, want)
				}
				checked++
			}
		}
	}
	if checked != 3 {
		t.Fatalf("checked %d containers, want workload, init and job", checked)
	}
}
