package formula

import (
	"reflect"
	"regexp"
	"testing"
	"time"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	zpkservice "github.com/w7panel/w7panel-zpk/common/service/w7/zpk"
	"sigs.k8s.io/yaml"
)

func TestImportedRemoteDependencyPreservesCompleteManifest(t *testing.T) {
	remote := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:              "Nginx 管理",
			Identifie:         "w7-traditiontool",
			Description:       "environment nginx",
			Author:            "w7",
			InstallOnlyOnce:   true,
			ClusterPrivileged: true,
			RegisterSite:      true,
			Type:              commonlogic.Docker_App,
			Version:           "1.2.3",
			Annotation: map[string]interface{}{
				"w7.cc/custom": "kept",
			},
		},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Name: "Nginx 管理"},
			ContainerV2s: []commonlogic.ContainerV2{{
				Name:  "manager",
				Image: "registry.example/w7-traditiontool:1.2.3",
			}},
			StartParams: []commonlogic.StartParams{{
				Name:       "ADMIN_PATH",
				ValuesText: "/__w7nginx",
				Required:   true,
			}},
			Depends: []commonlogic.Depend{{
				Identifie: "config-api",
				Type:      "in",
				From:      "https://zpk.example",
				Required:  true,
			}},
			Helm: commonlogic.Helm{
				Repository: "https://charts.example",
				Version:    "1.2.3",
				Configs:    []interface{}{map[string]interface{}{"name": "replicas", "value": "2"}},
			},
		},
		Source:  commonlogic.Source{Type: "zip", Url: "https://remote.example/backend.zip"},
		Web:     commonlogic.Source{Type: "zip", Url: "https://remote.example/frontend.zip"},
		Version: 7,
	}

	got := newImportedRemoteDependencyManifest(
		remote,
		"/Storage/202609/nginx.tgz",
		"/Storage/202609/nginx-backend.zip",
		map[string]string{
			"w7-traditiontool": "/Storage/202609/nginx-frontend.zip",
			"nginx-admin":      "/Storage/202609/nginx-admin.zip",
		},
	)

	if got.Application.Type != commonlogic.Docker_App {
		t.Fatalf("imported type = %q, want original %q", got.Application.Type, commonlogic.Docker_App)
	}
	if got.Platform.Helm.ChartName != "file:///Storage/202609/nginx.tgz" {
		t.Fatalf("helm chart path = %q", got.Platform.Helm.ChartName)
	}
	if got.Platform.Helm.Repository != "" {
		t.Fatalf("local helm chart retained repository %q", got.Platform.Helm.Repository)
	}
	if got.Source.Url != "file:///Storage/202609/nginx-backend.zip" || got.Web.Url != "file:///Storage/202609/nginx-frontend.zip" {
		t.Fatalf("local artifact paths were not applied: source=%#v web=%#v", got.Source, got.Web)
	}
	if got.Platform.StartParams[0].Name != "ADMIN_PATH" || got.Platform.Depends[0].Identifie != "config-api" {
		t.Fatalf("manifest configuration was dropped: startParams=%#v depends=%#v", got.Platform.StartParams, got.Platform.Depends)
	}
	if !reflect.DeepEqual(got.Platform.Helm.Configs, remote.Platform.Helm.Configs) {
		t.Fatalf("helm configs were dropped: got=%#v want=%#v", got.Platform.Helm.Configs, remote.Platform.Helm.Configs)
	}
	if !reflect.DeepEqual(got.Bindings, remote.Bindings) || got.Version != remote.Version {
		t.Fatalf("manifest metadata was dropped: bindings=%#v version=%d", got.Bindings, got.Version)
	}
	if !got.Application.InstallOnlyOnce || !got.Application.ClusterPrivileged || !got.Application.RegisterSite {
		t.Fatalf("application fields were dropped: %#v", got.Application)
	}
	if got.Application.Annotation["w7.cc/custom"] != "kept" {
		t.Fatalf("existing annotation was dropped: %#v", got.Application.Annotation)
	}
	if len(got.Platform.ContainerV2s) != 1 || got.Platform.ContainerV2s[0].CodeAttachUrl != "file:///Storage/202609/nginx-backend.zip" {
		t.Fatalf("code attachment was not rewritten: %#v", got.Platform.ContainerV2s)
	}
}

func TestImportedNativeDependencyDoesNotBecomeHelm(t *testing.T) {
	remote := commonlogic.Manifest{
		Application: commonlogic.Application{
			Identifie: "native-app",
			Type:      commonlogic.Docker_App,
		},
		Platform: commonlogic.Platform{
			ContainerV2s: []commonlogic.ContainerV2{{Name: "app", Image: "example/native:1"}},
		},
		Source: commonlogic.Source{Type: "zip", Url: "https://remote.example/native.zip"},
	}
	got := newImportedRemoteDependencyManifest(remote, "", "/Storage/202609/native.zip", nil)
	if got.Application.Type != commonlogic.Docker_App {
		t.Fatalf("imported type = %q, want %q", got.Application.Type, commonlogic.Docker_App)
	}
	if got.Platform.Helm.ChartName != "" || got.Platform.Helm.Repository != "" {
		t.Fatalf("native dependency unexpectedly gained Helm configuration: %#v", got.Platform.Helm)
	}
	if got.Source.Url != "file:///Storage/202609/native.zip" {
		t.Fatalf("backend path = %q", got.Source.Url)
	}
}

func TestParseRemoteFormulaManifestsIncludesChildManifests(t *testing.T) {
	root := commonlogic.Manifest{Application: commonlogic.Application{Identifie: "parent", Type: commonlogic.Docker_App}}
	child := commonlogic.Manifest{Application: commonlogic.Application{Identifie: "child", Type: commonlogic.PluginApp}}
	rootYAML, err := yaml.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	childYAML, err := yaml.Marshal(child)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := parseRemoteFormulaManifests(zpkFormulaInfo("parent", string(rootYAML), map[string]string{"child": string(childYAML)}))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Application.Identifie != "parent" || entries[1].Application.Identifie != "child" {
		t.Fatalf("entries = %#v", entries)
	}
}

func zpkFormulaInfo(rootIdentifie, manifest string, children map[string]string) zpkservice.FormulaInfoResp {
	return zpkservice.FormulaInfoResp{
		Manifest:       manifest,
		ChildManifests: children,
		HelmURLs:       map[string]string{rootIdentifie: "https://remote.example/root.tgz"},
	}
}

func TestRemoteDependencyStoragePathUsesStorageLayout(t *testing.T) {
	backendPath := remoteDependencyStoragePathForSource("https://zpk.example", "w7-traditiontool:backend", "1.2.3", ".zip")
	wantPattern := `^/Storage/` + time.Now().Format("200601") + `/[0-9a-f]{32}\.zip$`
	if !regexp.MustCompile(wantPattern).MatchString(backendPath) {
		t.Fatalf("storage path = %q, want pattern %q", backendPath, wantPattern)
	}

	frontendPath := remoteDependencyStoragePathForSource("https://zpk.example", "w7-traditiontool:frontend:admin", "1.2.3", ".zip")
	if frontendPath == backendPath {
		t.Fatalf("different assets share one storage path: %q", backendPath)
	}
}

func TestImportedRemoteDependencyPreservesMultiInstall(t *testing.T) {
	remote := commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "seller", InstallOnlyOnce: false},
	}
	imported := newImportedRemoteDependencyManifest(remote, "", "", nil)
	if imported.Application.InstallOnlyOnce {
		t.Fatal("multi-install child was changed to install-only-once")
	}
}
