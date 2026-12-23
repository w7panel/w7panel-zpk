package helm

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestChildSharesPVCWithParent(t *testing.T) {
	app := func(name, claim string) logic2.Manifest {
		return logic2.Manifest{Application: logic2.Application{Identifie: name}, Platform: logic2.Platform{
			Volumes:      []v1.Volume{{Name: "data", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: claim}}}},
			ContainerV2s: []logic2.ContainerV2{{Name: "app", VolumeMounts: []v1.VolumeMount{{Name: "data", MountPath: "/data"}}}},
		}}
	}
	for _, mode := range []string{"independent", "empty", "unmounted", "fixed shared", "named PVC", "indexed PVC", "index order", "other dependency", "service reference", "helm PVC", "helm renamed PVC"} {
		t.Run(mode, func(t *testing.T) {
			parent, child := app("parent", ""), app("child", "")
			want := false
			param := logic2.StartParams{Name: "PVC_NAME", ValuesText: "%PVC_NAME%", ModuleName: "parent"}
			switch mode {
			case "independent":
				parent.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "parent-data"
				child.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "child-data"
			case "unmounted":
				parent.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				child.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				child.Platform.ContainerV2s = nil
			case "fixed shared":
				parent.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				child.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				want = true
			case "named PVC":
				child.Platform.StartParams = []logic2.StartParams{param}
				want = true
			case "indexed PVC":
				param.ModuleName = "app[0]"
				child.Platform.StartParams = []logic2.StartParams{param}
				want = true
			case "index order":
				parent.Application.Order = 2
				child.Application.Order = 1
				param.ModuleName = "app[1]"
				child.Platform.StartParams = []logic2.StartParams{param}
				want = true
			case "other dependency":
				param.ModuleName = "other"
				child.Platform.StartParams = []logic2.StartParams{param}
			case "service reference":
				param.ValuesText = "%HOST%"
				child.Platform.StartParams = []logic2.StartParams{param}
			case "helm PVC", "helm renamed PVC":
				child.Platform.Helm.DependYamls = []logic2.HelmDependYaml{{Name: "app.yaml"}}
				child.Platform.Volumes = nil
				param.ModuleName = "app[0]"
				if mode == "helm renamed PVC" {
					param.Name = "persistence.existingClaim"
				}
				child.Platform.StartParams = []logic2.StartParams{param}
				want = true
			}
			allManifest := []*logic2.Manifest{&parent, &child}
			if mode == "index order" {
				allManifest = []*logic2.Manifest{&child, &parent}
			}
			packer := NewHelmPack(parent, allManifest, t.TempDir(), "0.1.0", false, "")
			before, err := yaml.Marshal(child)
			if err != nil {
				t.Fatal(err)
			}
			if packer.affinityError != nil {
				t.Fatal(packer.affinityError)
			}
			if got := len(packer.affinityDependencies[child.Application.Identifie]) > 0; got != want {
				t.Fatalf("got %v, want %v", got, want)
			}
			after, err := yaml.Marshal(child)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatal("source manifest changed")
			}
		})
	}
}

func TestSharedPVCAffinityPreservesAuthorRules(t *testing.T) {
	dir := t.TempDir()
	original := `affinity:
  nodeAffinity:
    preferredDuringSchedulingIgnoredDuringExecution:
      - weight: 1
        preference:
          matchExpressions:
            - key: disk
              operator: In
              values: [ssd]
  podAntiAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: kubernetes.io/hostname
        labelSelector:
          matchLabels: {app: other}
  podAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: topology.kubernetes.io/zone
        labelSelector:
          matchLabels: {app: peer}
    preferredDuringSchedulingIgnoredDuringExecution:
      - weight: 10
        podAffinityTerm:
          topologyKey: kubernetes.io/hostname
          labelSelector:
            matchLabels: {app: nearby}
`
	file := filepath.Join(dir, "values.yaml")
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	packer := &HelmPack{SharedStorageTargetApp: "root"}
	if err := packer.applyHelmPackageAffinity(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var before, after struct {
		Affinity v1.Affinity `json:"affinity"`
	}
	if err := yaml.Unmarshal([]byte(original), &before); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	oldTerms := before.Affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution
	newTerms := after.Affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution
	if len(newTerms) != 2 || !reflect.DeepEqual(oldTerms[0], newTerms[0]) {
		t.Fatal("author required term overwritten")
	}
	if newTerms[1].LabelSelector.MatchExpressions[1].Values[0] != "root" {
		t.Fatal("wrong storage anchor")
	}
	after.Affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution = oldTerms
	if !reflect.DeepEqual(before, after) {
		t.Fatal("other author rules changed")
	}
}

func affinityTestManifest(name string) logic2.Manifest {
	return logic2.Manifest{
		Application: logic2.Application{Identifie: name, Type: logic2.Docker_App},
		Platform: logic2.Platform{
			Workload:     logic2.Workload{Type: logic2.K8sWorkloadTypeDeployment},
			Volumes:      []v1.Volume{{Name: "data", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{}}}},
			ContainerV2s: []logic2.ContainerV2{{Name: "app", Image: "busybox:stable-uclibc", VolumeMounts: []v1.VolumeMount{{Name: "data", MountPath: "/data"}}}},
		},
	}
}

func TestSiblingAffinityRendersAllTargets(t *testing.T) {
	for _, helm := range []bool{false, true} {
		name := "generated"
		if helm {
			name = "helm"
		}
		t.Run(name, func(t *testing.T) {
			root, a, b, consumer := affinityTestManifest("root"), affinityTestManifest("storage-a"), affinityTestManifest("storage-b"), affinityTestManifest("consumer")
			consumer.Platform.StartParams = []logic2.StartParams{
				{Name: "PVC_NAME", ModuleName: "app[1]", ValuesText: "%PVC_NAME%"},
				{Name: "EXTRA_PVC", ModuleName: "app[2]", ValuesText: "%PVC_NAME%"},
			}
			consumer.Platform.Volumes = append(consumer.Platform.Volumes, v1.Volume{Name: "extra", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "{{ .Values.EXTRA_PVC }}"}}})
			consumer.Platform.ContainerV2s[0].VolumeMounts = append(consumer.Platform.ContainerV2s[0].VolumeMounts, v1.VolumeMount{Name: "extra", MountPath: "/extra"})
			if helm {
				for _, app := range []*logic2.Manifest{&root, &a, &b, &consumer} {
					app.Application.Type = logic2.HelmApp
					app.Platform.Helm.DependYamls = []logic2.HelmDependYaml{{Name: "deployment.yaml", Yaml: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .Chart.Name }}
spec:
  selector:
    matchLabels:
      app: {{ .Chart.Name }}
  template:
    metadata:
      labels:
        app: {{ .Chart.Name }}
        w7panel.com/identifie: {{ .Chart.Name }}
        w7panel.com/group-name: {{ .Release.Name }}
    spec:
      containers:
        - name: app
          image: busybox:stable-uclibc
      {{- with .Values.affinity }}
      affinity:
        {{- tpl (toYaml .) $ | nindent 8 }}
      {{- end }}
`}}
				}
			}
			output := t.TempDir()
			if err := PackManifestToHelm(root, []*logic2.Manifest{&root, &a, &b, &consumer}, output, false, ""); err != nil {
				t.Fatal(err)
			}
			objects := renderContractChart(t, filepath.Join(output, "root"), map[string]interface{}{
				"PVC_NAME":  "root-data",
				"storage-a": map[string]interface{}{"PVC_NAME": "a-data"},
				"storage-b": map[string]interface{}{"PVC_NAME": "b-data"},
				"consumer":  map[string]interface{}{"PVC_NAME": "a-data", "EXTRA_PVC": "b-data"},
			})
			count := 0
			for _, object := range contractObjectsOfKind(objects, "Deployment") {
				data, err := yaml.Marshal(object.Object)
				if err != nil {
					t.Fatal(err)
				}
				var deployment struct {
					Spec struct {
						Template v1.PodTemplateSpec `json:"template"`
					} `json:"spec"`
				}
				if err := yaml.Unmarshal(data, &deployment); err != nil {
					t.Fatal(err)
				}
				if deployment.Spec.Template.Labels["w7panel.com/identifie"] != "consumer" {
					if deployment.Spec.Template.Spec.Affinity != nil {
						t.Fatal("provider unexpectedly constrained")
					}
					continue
				}
				count++
				affinity := deployment.Spec.Template.Spec.Affinity
				if affinity == nil || affinity.PodAffinity == nil {
					t.Fatal("consumer affinity missing")
				}
				terms := affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution
				if len(terms) != 2 {
					t.Fatalf("terms %v, want both targets", terms)
				}
				expectedGroup := "isolated.contract"
				if helm {
					expectedGroup = "contract" // 自带模板仍使用原始 Release 名作为标签。
				}
				for index, target := range []string{"storage-a", "storage-b"} {
					term := terms[index]
					if term.TopologyKey != "kubernetes.io/hostname" || len(term.LabelSelector.MatchExpressions) != 2 {
						t.Fatalf("unexpected term %v", term)
					}
					if term.LabelSelector.MatchExpressions[0].Values[0] != expectedGroup || term.LabelSelector.MatchExpressions[1].Values[0] != target {
						t.Fatalf("wrong target %v", term)
					}
				}
			}
			if count != 1 {
				t.Fatal("consumer Deployment missing")
			}
		})
	}
}

func TestAffinityDependencyTargets(t *testing.T) {
	for _, mode := range []string{"sibling name", "sibling index", "self", "external", "cycle", "long cycle", "fixed sibling", "fixed reverse"} {
		t.Run(mode, func(t *testing.T) {
			root, a, b, c := affinityTestManifest("root"), affinityTestManifest("a"), affinityTestManifest("b"), affinityTestManifest("c")
			ref := func(app *logic2.Manifest, target string) {
				app.Platform.StartParams = []logic2.StartParams{{Name: "PVC_NAME", ModuleName: target, ValuesText: "%PVC_NAME%"}}
			}
			want := []string{"a"}
			switch mode {
			case "sibling name":
				ref(&b, "a")
			case "sibling index":
				ref(&b, "app[1]")
			case "self":
				ref(&b, "app[2]")
				want = nil
			case "external":
				ref(&b, "outside")
				want = nil
			case "cycle":
				ref(&a, "b")
				ref(&b, "a")
			case "long cycle":
				ref(&a, "b")
				ref(&b, "c")
				ref(&c, "a")
			case "fixed sibling":
				a.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				b.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
			case "fixed reverse":
				a.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				b.Platform.Volumes[0].PersistentVolumeClaim.ClaimName = "shared"
				a.Platform.Helm.DependYamls = []logic2.HelmDependYaml{{Name: "a.yaml"}}
				ref(&a, "b")
				want = nil
			}
			packer := NewHelmPack(root, []*logic2.Manifest{&root, &a, &b, &c}, t.TempDir(), "0.1.0", false, "")
			if mode == "cycle" || mode == "long cycle" {
				if packer.affinityError == nil {
					t.Fatal("cyclic affinity accepted")
				}
				if err := packer.PackToHelm(); err == nil {
					t.Fatal("cyclic pack succeeded")
				}
				entries, err := os.ReadDir(packer.OutputDir)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatal("cycle wrote Chart files")
				}
				return
			}
			if packer.affinityError != nil {
				t.Fatal(packer.affinityError)
			}
			if !reflect.DeepEqual(packer.affinityDependencies["b"], want) {
				t.Fatalf("b targets %v, want %v", packer.affinityDependencies["b"], want)
			}
			if mode == "fixed reverse" && !reflect.DeepEqual(packer.affinityDependencies["a"], []string{"b"}) {
				t.Fatalf("reverse dependency changed: %v", packer.affinityDependencies)
			}
		})
	}
}
