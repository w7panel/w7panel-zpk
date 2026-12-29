package helm

import (
	"crypto/sha256"
	"fmt"

	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

func packArtifactSidecarFixture(t *testing.T, enabled, privileged bool) (string, *commonlogic.Manifest) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	manifest := func(name string) commonlogic.Manifest {
		return commonlogic.Manifest{
			Application: commonlogic.Application{Name: name, Identifie: name, Type: commonlogic.Docker_App},
			Platform: commonlogic.Platform{
				BaseInfo:     commonlogic.BaseInfo{Name: name, Identifie: name},
				Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
				Shells:       []commonlogic.Shell{{Type: "post-install", Shell: "echo ready"}},
				ContainerV2s: []commonlogic.ContainerV2{{Name: name, Image: "busybox:stable"}},
			},
		}
	}
	parent := manifest("parent")
	parent.Application.RegisterSite = enabled
	if enabled {
		// The root manifest already receives this annotation from ApplyBaseInfo.
		parent.Application.Annotation = map[string]interface{}{"app.w7panel.com/inject-root-ca": "true"}
	}
	parent.Application.ClusterPrivileged = privileged
	child := manifest("child")
	// The child's imported flag deliberately disagrees with the artifact.
	child.Application.RegisterSite = !enabled
	child.Application.Annotation = map[string]interface{}{"keep": "child", "app.w7panel.com/inject-root-ca": "stale"}
	output := t.TempDir()
	packer := NewHelmPack(parent, []*commonlogic.Manifest{&child}, output, "0.1.0", false, "")
	if enabled {
		seedDir := t.TempDir()
		packer.sharedSidecarsDir = seedDir
		packer.Sidecars = []HelmSidecar{{Chart: "fixture-sidecar"}}
		files := map[string]string{
			"Chart.yaml": `apiVersion: v2
name: fixture-sidecar
type: library
version: 0.1.0
annotations:
  w7panel.com/sidecar-container-template: fixture.container
  w7panel.com/sidecar-resources-template: fixture.resources
`,
			"values.yaml": "{}\n",
			"templates/_sidecar.tpl": `{{- define "fixture.container" -}}
- name: fixture-sidecar
  image: busybox:stable
{{- end -}}
{{- define "fixture.resources" -}}
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: fixture-binding
subjects:
  - kind: ServiceAccount
    name: {{ .W7PanelArtifact.serviceAccountName | quote }}
    namespace: {{ .Release.Namespace }}
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: fixture-role
{{- end -}}
`,
		}
		for name, content := range files {
			path := filepath.Join(seedDir, "fixture-sidecar", name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := packer.PackToHelm(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(output, "parent"), &child
}

func renderArtifactSidecarFixture(t *testing.T, chartDir string, args ...string) []map[string]interface{} {
	t.Helper()
	command := []string{"template", "review", chartDir, "--namespace", "review-ns", "--set", "global.panel.userName=review", "--set", "DOMAIN_URL=site.example.test"}
	out, err := exec.Command("helm", append(command, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("render chart: %v\n%s", err, out)
	}
	decoder := k8syaml.NewYAMLOrJSONDecoder(strings.NewReader(string(out)), 4096)
	var objects []map[string]interface{}
	for {
		var object map[string]interface{}
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if object != nil {
			objects = append(objects, object)
		}
	}
	return objects
}

func TestArtifactSidecarsShareResources(t *testing.T) {
	for _, tt := range []struct {
		name       string
		privileged bool
		account    string
	}{
		{name: "default account", account: "default"},
		{name: "original privileged account", privileged: true, account: "review-parent"},
		{name: "custom existing account", privileged: true, account: "custom-account"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chartDir, child := packArtifactSidecarFixture(t, true, tt.privileged)
			var args []string
			if tt.account == "custom-account" {
				args = []string{"--set", "serviceAccount.name=" + tt.account, "--set", "child.serviceAccount.name=" + tt.account}
			}
			objects := renderArtifactSidecarFixture(t, chartDir, args...)
			counts := make(map[string]int)
			for _, object := range objects {
				kind := object["kind"].(string)
				counts[kind]++
				switch kind {
				case "ServiceAccount":
					if object["metadata"].(map[string]interface{})["name"] != tt.account {
						t.Fatalf("wrong shared account: %v", object)
					}
				case "RoleBinding", "ClusterRoleBinding":
					subjects := object["subjects"].([]interface{})
					if len(subjects) != 1 {
						t.Fatalf("expected one account: %v", subjects)
					}
					subject := subjects[0].(map[string]interface{})
					if subject["name"] != tt.account || subject["namespace"] != "review-ns" {
						t.Fatalf("wrong permission subject: %v", subject)
					}
				case "Secret":
					annotations := object["metadata"].(map[string]interface{})["annotations"].(map[string]interface{})
					if annotations["kubernetes.io/service-account.name"] != tt.account {
						t.Fatalf("token belongs to wrong account: %v", annotations)
					}
				case "Deployment", "Job":
					template := object["spec"].(map[string]interface{})["template"].(map[string]interface{})
					pod := template["spec"].(map[string]interface{})
					if pod["serviceAccountName"] != tt.account {
						t.Fatalf("%s uses wrong account: %v", kind, pod["serviceAccountName"])
					}
					if kind == "Deployment" {
						annotations := template["metadata"].(map[string]interface{})["annotations"].(map[string]interface{})
						if annotations["app.w7panel.com/inject-root-ca"] != "true" {
							t.Fatalf("missing CA annotation: %v", annotations)
						}
						containers := pod["containers"].([]interface{})
						if len(containers) != 2 || containers[1].(map[string]interface{})["name"] != "fixture-sidecar" {
							t.Fatalf("missing child/main sidecar: %v", containers)
						}
					}
				}
			}
			if counts["RoleBinding"] != 1+counts["ServiceAccount"] || counts["ClusterRole"]+counts["ClusterRoleBinding"] != 0 || counts["Site"] != 1 || counts["Deployment"] != 2 || counts["Job"] != 2 {
				t.Fatalf("unexpected resource counts: %v", counts)
			}
			wantPrivileges := 0
			if tt.privileged {
				wantPrivileges = 1
			}
			for _, kind := range []string{"ServiceAccount", "Role", "Secret"} {
				if counts[kind] != wantPrivileges {
					t.Fatalf("%s count=%d; want %d", kind, counts[kind], wantPrivileges)
				}
			}
			if child.Application.RegisterSite || child.Application.Annotation["app.w7panel.com/inject-root-ca"] != "stale" {
				t.Fatalf("packing modified the original child manifest: %v", child.Application)
			}
		})
	}
}

func TestArtifactWithoutSiteIgnoresImportedChildSidecarFlag(t *testing.T) {
	chartDir, child := packArtifactSidecarFixture(t, false, false)
	objects := renderArtifactSidecarFixture(t, chartDir)
	for _, object := range objects {
		if object["kind"] == "Site" || object["kind"] == "RoleBinding" {
			t.Fatalf("disabled artifact emitted sidecar/site resources: %v", object)
		}
		if object["kind"] == "Deployment" {
			template := object["spec"].(map[string]interface{})["template"].(map[string]interface{})
			containers := template["spec"].(map[string]interface{})["containers"].([]interface{})
			if len(containers) != 1 {
				t.Fatalf("disabled artifact injected a sidecar: %v", containers)
			}
		}
	}
	if !child.Application.RegisterSite || child.Application.Annotation["app.w7panel.com/inject-root-ca"] != "stale" {
		t.Fatal("packing modified the imported manifest")
	}
}

func TestSharedSidecarAccountWithDisabledChild(t *testing.T) {
	chartDir, _ := packArtifactSidecarFixture(t, true, false)
	chartPath := filepath.Join(chartDir, "Chart.yaml")
	data, err := os.ReadFile(chartPath)
	if err != nil {
		t.Fatal(err)
	}
	var chart ChartYAML
	if err := yaml.Unmarshal(data, &chart); err != nil {
		t.Fatal(err)
	}
	for i := range chart.Dependencies {
		if chart.Dependencies[i].Name == "child" {
			chart.Dependencies[i].Condition = "child.enabled"
		}
	}
	if err := writeYAMLFile(chartPath, chart); err != nil {
		t.Fatal(err)
	}
	objects := renderArtifactSidecarFixture(t, chartDir, "--set", "child.enabled=false", "--set", "serviceAccount.name=main-account")
	for _, object := range objects {
		if object["kind"] == "RoleBinding" {
			subjects := object["subjects"].([]interface{})
			if len(subjects) != 1 || subjects[0].(map[string]interface{})["name"] != "main-account" {
				t.Fatalf("disabled child's account was authorized: %v", subjects)
			}
			return
		}
	}
	t.Fatal("missing shared binding")
}

func TestSharedSidecarRejectsConflictingChildName(t *testing.T) {
	packer := &HelmPack{
		Sidecars: []HelmSidecar{{Chart: "reserved-sidecar"}},
		SubManifest: map[string]commonlogic.Manifest{
			"reserved-sidecar": {Application: commonlogic.Application{Identifie: "reserved-sidecar"}},
		},
	}
	if err := packer.generateSubCharts(t.TempDir()); err == nil || !strings.Contains(err.Error(), "重名") {
		t.Fatalf("expected a sidecar/child name collision error, got %v", err)
	}
}

func TestArtifactSidecarUsesExistingUserHelmAccount(t *testing.T) {
	seed, child := packArtifactSidecarFixture(t, true, false)
	parent := commonlogic.Manifest{
		Application: commonlogic.Application{Name: "helm-parent", Identifie: "helm-parent", Type: commonlogic.HelmApp},
		Platform: commonlogic.Platform{Helm: commonlogic.Helm{DependYamls: []commonlogic.HelmDependYaml{{Name: "deployment.yaml", Yaml: `apiVersion: v1
kind: ServiceAccount
metadata:
  name: helm-existing
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: user-workload
spec:
  selector:
    matchLabels: {app: user-workload}
  template:
    metadata:
      labels: {app: user-workload}
    spec:
      serviceAccountName: helm-existing
      containers:
        - name: main
          image: busybox:stable
        {{- include "w7panel.sidecars.containers" . | nindent 8 }}
`}}}},
	}
	output := t.TempDir()
	root := filepath.Join(output, "helm-parent")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeYAMLFile(filepath.Join(root, "values.yaml"), map[string]interface{}{
		"w7panelArtifact": map[string]interface{}{"serviceAccountName": "helm-existing"},
	}); err != nil {
		t.Fatal(err)
	}
	packer := NewHelmPack(parent, []*commonlogic.Manifest{child}, output, "0.1.0", false, "")
	packer.sharedSidecarsDir = filepath.Join(seed, "charts")
	packer.Sidecars = []HelmSidecar{{Chart: "fixture-sidecar"}}
	if err := packer.PackToHelm(); err != nil {
		t.Fatal(err)
	}
	objects := renderArtifactSidecarFixture(t, root, "--set", "child.serviceAccount.name=helm-existing")
	counts := map[string]int{}
	for _, obj := range objects {
		kind := obj["kind"].(string)
		counts[kind]++
		switch kind {
		case "ServiceAccount":
			if obj["metadata"].(map[string]interface{})["name"] != "helm-existing" {
				t.Fatal(obj)
			}
		case "Deployment", "Job":
			pod := obj["spec"].(map[string]interface{})["template"].(map[string]interface{})["spec"].(map[string]interface{})
			if pod["serviceAccountName"] != "helm-existing" {
				t.Fatal(pod)
			}
		case "RoleBinding":
			subjects := obj["subjects"].([]interface{})
			if len(subjects) != 1 || subjects[0].(map[string]interface{})["name"] != "helm-existing" {
				t.Fatal(subjects)
			}
		}
	}
	if counts["ServiceAccount"] != 1 || counts["Deployment"] != 2 || counts["Job"] != 1 || counts["RoleBinding"] != 1 {
		t.Fatal(counts)
	}
	for _, kind := range []string{"ClusterRole", "ClusterRoleBinding", "Secret"} {
		if counts[kind] != 0 {
			t.Fatal(counts)
		}
	}
}

func TestArtifactSharedAccountWithPrivilegesWithoutSidecar(t *testing.T) {
	chartDir, _ := packArtifactSidecarFixture(t, false, true)
	objects := renderArtifactSidecarFixture(t, chartDir)
	counts := map[string]int{}
	for _, obj := range objects {
		kind := obj["kind"].(string)
		counts[kind]++
		if kind == "Deployment" || kind == "Job" {
			pod := obj["spec"].(map[string]interface{})["template"].(map[string]interface{})["spec"].(map[string]interface{})
			if pod["serviceAccountName"] != "review-parent" {
				t.Fatal(pod)
			}
		}
	}
	for _, kind := range []string{"ServiceAccount", "Role", "Secret"} {
		if counts[kind] != 1 {
			t.Fatal(counts)
		}
	}
	if counts["RoleBinding"] != 1 || counts["ClusterRole"]+counts["ClusterRoleBinding"] != 0 || counts["Site"] != 0 || counts["Deployment"] != 2 || counts["Job"] != 2 {
		t.Fatal(counts)
	}
}

func TestRuntimeAccountRules(t *testing.T) {
	dir, _ := packArtifactSidecarFixture(t, false, true)
	for _, obj := range renderArtifactSidecarFixture(t, dir) {
		switch obj["kind"] {
		case "ServiceAccount":
			meta := obj["metadata"].(map[string]interface{})
			if meta["labels"].(map[string]interface{})["w7panel.com/restrict-resources"] != "true" {
				t.Fatal(meta)
			}
		case "Role":
			for _, item := range obj["rules"].([]interface{}) {
				rule := item.(map[string]interface{})
				for _, verb := range rule["verbs"].([]interface{}) {
					switch verb {
					case "get", "list", "watch":
					case "update", "patch":
						for _, resource := range rule["resources"].([]interface{}) {
							switch resource {
							case "pods", "deployments", "daemonsets", "statefulsets", "replicasets":
							default:
								t.Fatal("unexpected write permission", rule)
							}
						}
					default:
						t.Fatal("unexpected verb", rule)
					}
				}
			}
		case "RoleBinding":
			if obj["roleRef"].(map[string]interface{})["kind"] != "Role" {
				t.Fatal(obj)
			}
		case "ClusterRole", "ClusterRoleBinding":
			t.Fatal(obj)
		}
	}
}

func TestRuntimePolicyBinding(t *testing.T) {
	for _, privileged := range []bool{false, true} {
		dir, _ := packArtifactSidecarFixture(t, false, privileged)
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte("review-ns/review-parent")))
		name := "w7panel-runtime-" + hash[:32]
		counts := map[string]int{}
		for _, obj := range renderArtifactSidecarFixture(t, dir) {
			kind, _ := obj["kind"].(string)
			if kind != "ValidatingAdmissionPolicy" && kind != "ValidatingAdmissionPolicyBinding" {
				continue
			}
			counts[kind]++
			if obj["metadata"].(map[string]interface{})["name"] != name {
				t.Fatal(obj)
			}
			spec := obj["spec"].(map[string]interface{})
			if kind == "ValidatingAdmissionPolicy" {
				if spec["failurePolicy"] != "Fail" || len(spec["validations"].([]interface{})) != 4 {
					t.Fatal(spec)
				}
				continue
			}
			ref := spec["paramRef"].(map[string]interface{})
			if spec["policyName"] != name || ref["namespace"] != "review-ns" || ref["name"] != "review-parent" || spec["validationActions"].([]interface{})[0] != "Deny" {
				t.Fatal(obj)
			}
		}
		want := 0
		if privileged {
			want = 1
		}
		if counts["ValidatingAdmissionPolicy"] != want || counts["ValidatingAdmissionPolicyBinding"] != want {
			t.Fatal(counts)
		}
	}
}
