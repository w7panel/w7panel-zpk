package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestSharedStorageAffinityUsesHelmReleaseGroup(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	claimVolume := func() v1.Volume {
		return v1.Volume{Name: "data", VolumeSource: v1.VolumeSource{
			PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "fixed-shared"},
		}}
	}
	workload := func(image string) []commonlogic.ContainerV2 {
		return []commonlogic.ContainerV2{{Name: "app", Image: image, VolumeMounts: []v1.VolumeMount{{Name: "data", MountPath: "/data"}}}}
	}
	parent := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "parent"},
		Platform: commonlogic.Platform{
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: workload("example.invalid/parent:1"),
			Volumes:      []v1.Volume{claimVolume()},
		},
	}
	child := &commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "child"},
		Platform: commonlogic.Platform{
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: workload("example.invalid/child:1"),
			Shells:       []commonlogic.Shell{{Type: "custom", Shell: "echo child"}},
			Volumes:      []v1.Volume{claimVolume()},
		},
	}
	outputDir := t.TempDir()
	if err := PackManifestToHelm(parent, []*commonlogic.Manifest{child}, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}
	chartDir := filepath.Join(outputDir, "parent")
	rendered, err := exec.Command("helm", "template", "parent-instance", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	content := string(rendered)
	if strings.Count(content, `w7panel.com/group-name: "parent-instance"`) < 3 {
		t.Fatalf("parent, child, and child Job pods must carry the release group label:\n%s", content)
	}
	if !strings.Contains(content, "key: w7panel.com/group-name") || !strings.Contains(content, "- 'parent-instance'") {
		t.Fatalf("shared-storage affinity must target the release group:\n%s", content)
	}
	if !strings.Contains(content, "key: w7panel.com/identifie") || !strings.Contains(content, "- parent") {
		t.Fatalf("shared-storage affinity must target the parent application:\n%s", content)
	}
}

// Both parent and child are user Helm YAML inputs. Child placement must be
// explicit even when the packer passes a parent storage target.
func TestHelmSubApplicationSchedulingIsExplicit(t *testing.T) {
	for _, mode := range []string{"none", "preferred", "required", "shared"} {
		t.Run(mode, func(t *testing.T) {
			manifest := func(name string) commonlogic.Manifest {
				return commonlogic.Manifest{
					Application: commonlogic.Application{Identifie: name, Type: commonlogic.HelmApp},
					Platform: commonlogic.Platform{Helm: commonlogic.Helm{DependYamls: []commonlogic.HelmDependYaml{{
						Name: "deployment.yaml",
						Yaml: `apiVersion: apps/v1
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
        w7panel.com/group-name: {{ .Release.Name }}
        w7panel.com/identifie: {{ .Chart.Name }}
    spec:
      containers:
        - name: app
          image: busybox:stable-uclibc
          volumeMounts:
            - name: data
              mountPath: /data
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: {{ default (printf "%s-data" .Chart.Name) .Values.PVC_NAME }}
      {{- with .Values.affinity }}
      affinity:
        {{- tpl (toYaml .) $ | nindent 8 }}
      {{- end }}
`,
					}}}},
				}
			}
			parent, child := manifest("parent"), manifest("child")
			if mode == "shared" {
				parent.Platform.StartParams = []commonlogic.StartParams{{Name: "PVC_NAME", ValuesText: "%PVC_NAME%"}}
				child.Platform.StartParams = []commonlogic.StartParams{{Name: "PVC_NAME", ValuesText: "%PVC_NAME%", ModuleName: "app[0]"}}
			}
			var affinity map[string]interface{}
			switch mode {
			case "preferred":
				affinity = preferredPodAffinityByGroupName("{{ .Release.Name }}", "parent")
			case "required":
				affinity = podAffinityByGroupName("{{ .Release.Name }}", "parent")
			}
			if affinity != nil {
				value, err := yaml.Marshal(affinity)
				if err != nil {
					t.Fatal(err)
				}
				child.Platform.Helm.Configs = []interface{}{map[string]interface{}{"name": "affinity", "value": string(value)}}
			}
			output := t.TempDir()
			if err := PackManifestToHelm(parent, []*commonlogic.Manifest{&child}, output, false, ""); err != nil {
				t.Fatal(err)
			}
			var overrides map[string]interface{}
			if mode == "shared" {
				overrides = map[string]interface{}{"PVC_NAME": "shared-data", "child": map[string]interface{}{"PVC_NAME": "shared-data"}}
			}
			objects := renderContractChart(t, filepath.Join(output, "parent"), overrides)
			deployments := contractObjectsOfKind(objects, "Deployment")
			if len(deployments) != 2 {
				t.Fatalf("deployments = %d", len(deployments))
			}
			for _, object := range deployments {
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
				pod := deployment.Spec.Template.Spec
				wantClaim := object.GetName() + "-data"
				if mode == "shared" {
					wantClaim = "shared-data"
				}
				if pod.Volumes[0].PersistentVolumeClaim.ClaimName != wantClaim {
					t.Fatal("independent PVC changed")
				}
				if object.GetName() == "parent" || mode == "none" {
					if pod.Affinity != nil {
						t.Fatalf("unexpected automatic affinity: %#v", pod.Affinity)
					}
					continue
				}
				if pod.Affinity == nil || pod.Affinity.PodAffinity == nil {
					t.Fatal("explicit affinity missing")
				}
				pa := pod.Affinity.PodAffinity
				var term v1.PodAffinityTerm
				if mode == "preferred" {
					if len(pa.RequiredDuringSchedulingIgnoredDuringExecution) != 0 || len(pa.PreferredDuringSchedulingIgnoredDuringExecution) != 1 {
						t.Fatal("preferred became required")
					}
					term = pa.PreferredDuringSchedulingIgnoredDuringExecution[0].PodAffinityTerm
				} else {
					if len(pa.RequiredDuringSchedulingIgnoredDuringExecution) != 1 || len(pa.PreferredDuringSchedulingIgnoredDuringExecution) != 0 {
						t.Fatal("required affinity changed")
					}
					term = pa.RequiredDuringSchedulingIgnoredDuringExecution[0]
				}
				if term.TopologyKey != "kubernetes.io/hostname" || len(term.LabelSelector.MatchExpressions) != 2 {
					t.Fatalf("unexpected selector: %#v", term)
				}
				if term.LabelSelector.MatchExpressions[0].Values[0] != "contract" || term.LabelSelector.MatchExpressions[1].Values[0] != "parent" {
					t.Fatalf("incorrect target: %#v", term)
				}
			}
		})
	}
}

func TestPluginStorageAffinityUsesTraditionReleaseName(t *testing.T) {
	raw, err := yaml.Marshal(pluginPodAffinityValues("php-env"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if !strings.Contains(content, "key: w7panel.com/group-name") {
		t.Fatalf("traditional affinity must match the environment release group:\n%s", content)
	}
	if !strings.Contains(content, "PHP_ENV_RELEASE_NAME") {
		t.Fatalf("traditional affinity must use the environment release start parameter:\n%s", content)
	}
	if !strings.Contains(content, "- php-env") {
		t.Fatalf("plugin affinity must target the traditional application:\n%s", content)
	}
	preferredRaw, err := yaml.Marshal(pluginPodPreferredAffinityValues("php-env"))
	if err != nil {
		t.Fatal(err)
	}
	preferredContent := string(preferredRaw)
	for _, expected := range []string{
		"preferredDuringSchedulingIgnoredDuringExecution",
		"weight: 100",
		"PHP_ENV_RELEASE_NAME",
		"- php-env",
	} {
		if !strings.Contains(preferredContent, expected) {
			t.Fatalf("traditional preferred Job affinity must contain %q:\n%s", expected, preferredContent)
		}
	}
}

func TestShellJobAffinityUsesHookType(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo"},
		Platform: commonlogic.Platform{
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "app", Image: "busybox:stable-uclibc"}},
			Shells: []commonlogic.Shell{
				{Type: "pre-install,pre-upgrade", Shell: "true", Container: "app"},
				{Type: "pre-upgrade", Shell: "true", Container: "app"},
				{Type: "post-install", Shell: "true", Container: "app"},
			},
		},
	}
	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}
	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	valuesContent, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]interface{})
	if err = yaml.Unmarshal(valuesContent, &values); err != nil {
		t.Fatalf("parse generated values: %v\n%s", err, valuesContent)
	}
	jobSettings, ok := values["job"].(map[string]interface{})
	if !ok {
		t.Fatalf("job settings must be grouped under job: %#v", values)
	}
	for _, key := range []string{"affinity", "preferredAffinity"} {
		if _, exists := jobSettings[key]; !exists {
			t.Fatalf("job.%s is missing: %#v", key, jobSettings)
		}
	}
	for _, legacyKey := range []string{"jobAffinity", "jobPreferredAffinity"} {
		if _, exists := values[legacyKey]; exists {
			t.Fatalf("legacy top-level %s must not be generated: %#v", legacyKey, values)
		}
	}

	installOutput, err := exec.Command("helm", "template", "demo-instance", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm install render failed: %v\n%s", err, installOutput)
	}
	preInstallJob := renderedJobWithHook(t, string(installOutput), "pre-install,pre-upgrade")
	if !strings.Contains(preInstallJob, "preferredDuringSchedulingIgnoredDuringExecution:") ||
		strings.Contains(preInstallJob, "requiredDuringSchedulingIgnoredDuringExecution:") {
		t.Fatalf("pre-install Job must use preferred affinity before the workload exists:\n%s", preInstallJob)
	}
	postInstallJob := renderedJobWithHook(t, string(installOutput), "post-install")
	if !strings.Contains(postInstallJob, "requiredDuringSchedulingIgnoredDuringExecution:") ||
		strings.Contains(postInstallJob, "preferredDuringSchedulingIgnoredDuringExecution:") {
		t.Fatalf("post-install Job must require affinity after the workload exists:\n%s", postInstallJob)
	}
	preUpgradeOnlyJob := renderedJobWithHook(t, string(installOutput), "pre-upgrade")
	if !strings.Contains(preUpgradeOnlyJob, "requiredDuringSchedulingIgnoredDuringExecution:") ||
		strings.Contains(preUpgradeOnlyJob, "preferredDuringSchedulingIgnoredDuringExecution:") {
		t.Fatalf("standalone pre-upgrade Job must require affinity to the existing workload:\n%s", preUpgradeOnlyJob)
	}

	upgradeOutput, err := exec.Command("helm", "template", "demo-instance", chartDir, "--is-upgrade").CombinedOutput()
	if err != nil {
		t.Fatalf("helm upgrade render failed: %v\n%s", err, upgradeOutput)
	}
	preUpgradeJob := renderedJobWithHook(t, string(upgradeOutput), "pre-install,pre-upgrade")
	if !strings.Contains(preUpgradeJob, "preferredDuringSchedulingIgnoredDuringExecution:") ||
		strings.Contains(preUpgradeJob, "requiredDuringSchedulingIgnoredDuringExecution:") {
		t.Fatalf("combined install/upgrade Job must keep preferred affinity on upgrade:\n%s", preUpgradeJob)
	}
}

func renderedJobWithHook(t *testing.T, rendered, hook string) string {
	t.Helper()
	needle := "helm.sh/hook: " + hook
	for _, document := range strings.Split(rendered, "\n---") {
		if strings.Contains(document, "kind: Job") && strings.Contains(document, needle) {
			return document
		}
	}
	t.Fatalf("rendered chart does not contain Job hook %q:\n%s", hook, rendered)
	return ""
}
