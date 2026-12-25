package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestPackManifestToHelmPackagesMicroAppTemplateForChild(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	parent := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "parent"},
		Web:         commonlogic.Source{Url: "https://example.invalid/parent.zip"},
	}
	child := &commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Child",
			Identifie: "child",
			Version:   "1.2.3",
		},
		Web: commonlogic.Source{Url: "https://example.invalid/child.zip"},
	}

	for _, manifest := range []*commonlogic.Manifest{&parent, child} {
		manifest.Application.Type = "native"
		for _, role := range []string{"founder", "normal"} {
			manifest.Bindings = append(manifest.Bindings, commonlogic.Bindings{
				Name: role, Support: "thirdparty_cd", LoadMode: "static_hosting",
				BackendConfig: commonlogic.BackendConfig{Type: "internal", BackendUrl: manifest.Application.Identifie, BackendPort: 8080},
			})
		}
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(parent, []*commonlogic.Manifest{child}, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	childMicroAppPath := filepath.Join(outputDir, "parent", "charts", "child", "templates", "microapp.yaml")
	content, err := os.ReadFile(childMicroAppPath)
	if err != nil {
		t.Fatalf("child MicroApp template was not packaged: %v", err)
	}
	if !strings.Contains(string(content), `w7panel.com/identifie: "child"`) {
		t.Fatalf("child MicroApp template has the wrong application identifier:\n%s", content)
	}

	chartDir := filepath.Join(outputDir, "parent")
	rendered, err := exec.Command("helm", "template", "parent-instance", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	for _, want := range []string{
		"kind: MicroApp\nmetadata:\n  name: parent-instance\n",
		"kind: MicroApp\nmetadata:\n  name: parent-instance-child\n",
	} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("rendered chart does not contain %q:\n%s", want, rendered)
		}
	}
	microAppCount := 0
	for _, document := range strings.Split(string(rendered), "\n---") {
		if !strings.Contains(document, "kind: MicroApp\n") {
			continue
		}
		if !strings.Contains(document, "apiVersion: w7panel.w7.com/v1alpha1\n") {
			t.Fatalf("MicroApp has the wrong API group:\n%s", document)
		}
		microAppCount++
		var microApp struct {
			Metadata struct {
				Name        string            `json:"name"`
				Labels      map[string]string `json:"labels"`
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
			Spec struct {
				Bindings []commonlogic.Bindings `json:"bindings"`
				Config   struct {
					Props struct {
						RoleConfig map[string]struct {
							FrontendProps map[string]string `json:"frontend_props"`
						} `json:"roleConfig"`
					} `json:"props"`
				} `json:"config-v2"`
			} `json:"spec"`
		}
		if err := yaml.Unmarshal([]byte(document), &microApp); err != nil {
			t.Fatal(err)
		}
		if len(microApp.Spec.Bindings) != 2 {
			t.Fatalf("missing menu bindings: %v", microApp.Spec.Bindings)
		}
		wantURL := "/panel-api/v1/microapp/" + microApp.Metadata.Name + "/proxy"
		for i, role := range []string{"founder", "normal"} {
			if _, ok := microApp.Metadata.Labels["role.w7.cc/"+role]; ok {
				t.Fatalf("unexpected legacy role label for %s", role)
			}
			if binding := microApp.Spec.Bindings[i]; binding.Name != role || binding.Support != "thirdparty_cd" {
				t.Fatalf("unexpected binding for %s: %+v", role, binding)
			}
			props := microApp.Spec.Config.Props.RoleConfig[role].FrontendProps
			if props["url"] != wantURL || props["group"] != "parent-instance" {
				t.Fatalf("MicroApp %s role %s frontend props = %#v, want url %q and parent group", microApp.Metadata.Name, role, props, wantURL)
			}
		}
		if microApp.Metadata.Labels["w7panel.com/group-name"] != "parent-instance" || microApp.Metadata.Labels["w7.cc/group-name"] != "parent-instance" {
			t.Fatalf("MicroApp does not retain the parent release group label:\n%s", document)
		}
		current, ok := microApp.Metadata.Annotations["addon.w7panel.com/manifest-type"]
		legacy := microApp.Metadata.Annotations["w7.cc/manifest-type"]
		_, panelOK := microApp.Metadata.Annotations["w7panel.com/manifest-type"]
		if !ok || current != "native" || legacy != current || panelOK {
			t.Fatalf("inconsistent MicroApp type: %v", microApp.Metadata.Annotations)
		}
	}
	if microAppCount != 2 {
		t.Fatalf("rendered MicroApp count = %d, want 2:\n%s", microAppCount, rendered)
	}
}

func TestPackManifestToHelmInjectsApplicationName(t *testing.T) {
	binding := func(name, backend string) commonlogic.Bindings {
		return commonlogic.Bindings{
			Name: name,
			Menu: []commonlogic.Menu{{Title: "控制台"}},
			BackendConfig: commonlogic.BackendConfig{
				Type:          "internal",
				BackendUrl:    backend,
				FrontendProps: map[string]string{"app_name": "incorrect"},
			},
		}
	}
	parent := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "parent-app"},
		Bindings: []commonlogic.Bindings{
			binding("parent", "parent-app"),
			binding("child", "child-app"),
		},
	}
	child := &commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "child-app"},
		Bindings:    []commonlogic.Bindings{binding("child", "child-app")},
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(parent, []*commonlogic.Manifest{child}, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	tests := []struct {
		valuesPath string
		wantCount  int
	}{
		{
			valuesPath: filepath.Join(outputDir, "parent-app", "values.yaml"),
			wantCount:  2,
		},
		{
			valuesPath: filepath.Join(outputDir, "parent-app", "charts", "child-app", "values.yaml"),
			wantCount:  1,
		},
	}
	for _, tt := range tests {
		content, err := os.ReadFile(tt.valuesPath)
		if err != nil {
			t.Fatal(err)
		}
		values := make(map[string]interface{})
		if err = yaml.Unmarshal(content, &values); err != nil {
			t.Fatal(err)
		}
		backendConfigs := values["backend_config"].([]interface{})
		for index := 0; index < tt.wantCount; index++ {
			backend := backendConfigs[index].(map[string]interface{})
			frontendProps := backend["frontend_props"].(map[string]interface{})
			if got := frontendProps["app_name"]; got != `{{ include "__cur__.fullname" . }}` {
				t.Fatalf("%s backend %d app_name = %v", tt.valuesPath, index, got)
			}
			if _, exists := frontendProps["app_identify"]; exists {
				t.Fatalf("%s backend %d still contains app_identify", tt.valuesPath, index)
			}
		}
	}
}

func TestHelmPackageMicroAppUsesSelfContainedFullnameHelper(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Helm Demo",
			Identifie: "helm-demo",
			Type:      commonlogic.HelmApp,
			Version:   "1.0.0",
		},
		Bindings: []commonlogic.Bindings{{
			Name:     "normal",
			LoadMode: "static_hosting",
			Menu:     []commonlogic.Menu{{Title: "控制台"}},
			BackendConfig: commonlogic.BackendConfig{
				Type:        "internal",
				BackendUrl:  "helm-demo",
				BackendPort: 8080,
			},
		}},
		Platform: commonlogic.Platform{
			Helm: commonlogic.Helm{
				DependYamls: []commonlogic.HelmDependYaml{{
					Name: "configmap.yaml",
					Yaml: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: helm-demo\n",
				}},
			},
		},
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	rendered, err := exec.Command("helm", "template", "demo-instance", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	if !strings.Contains(string(rendered), "app_name: demo-instance-helm-demo") {
		t.Fatalf("rendered MicroApp has the wrong app_name:\n%s", rendered)
	}
}

func TestShouldPackageMicroApp(t *testing.T) {
	tests := []struct {
		name     string
		manifest commonlogic.Manifest
		want     bool
	}{
		{
			name: "no frontend package or menu",
		},
		{
			name: "frontend package",
			manifest: commonlogic.Manifest{
				Web: commonlogic.Source{Url: "https://example.com/frontend.zip"},
			},
			want: true,
		},
		{
			name: "frontend menu",
			manifest: commonlogic.Manifest{
				Bindings: []commonlogic.Bindings{{
					Menu: []commonlogic.Menu{{Title: "控制台"}},
				}},
			},
			want: true,
		},
		{
			name: "binding without menu",
			manifest: commonlogic.Manifest{
				Bindings: []commonlogic.Bindings{{Title: "后台接口"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldPackageMicroApp(tt.manifest); got != tt.want {
				t.Fatalf("shouldPackageMicroApp() = %v, want %v", got, tt.want)
			}
		})
	}
}
