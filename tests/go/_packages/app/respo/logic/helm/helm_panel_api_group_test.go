package helm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDynamicPackagePanelAPIGroupMigration(t *testing.T) {
	root, child := contractManifest(), contractManifest()
	root.Application.Name = "示例 apiVersion: w7panel.w7.com/v1alpha1"
	root.Web.Url = "https://example.invalid/web.zip"
	child.Application.Identifie = "worker"
	child.Platform.BaseInfo.Identifie = "worker"
	child.Web.Url = "https://example.invalid/worker.zip"
	manifests := []*logic.Manifest{&root, &child}
	dir := t.TempDir()
	if err := PackManifestToHelm(root, manifests, dir, false, ""); err != nil {
		t.Fatal(err)
	}
	// 单独生成真实 Site 模板，避免下载远程 Sidecar。
	chart := filepath.Join(dir, root.Application.Identifie)
	root.Application.RegisterSite = true
	if err := (&HelmPack{}).generateRegisterSiteJobTemplate(filepath.Join(chart, "templates"), root); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "app.tgz")
	if err := function.ZipHelmChart(chart, archive); err != nil {
		t.Fatal(err)
	}
	options := []DynamicHelmPackageOption{
		WithMicroAppSubchart("zpk-market", root.Application, nil),
		WithResourceMetadataMigration(root, manifests),
	}
	options = append(options, BuildResourceSellerHelmOptions(root.Application, "https://example.invalid/info/demo")...)
	legacy, err := BuildDynamicHelmPackage(archive, options...)
	if err != nil {
		t.Fatal(err)
	}
	options = append(options, WithPanelAPIGroupMigration())
	migrated, err := BuildDynamicHelmPackage(archive, options...)
	if err != nil {
		t.Fatal(err)
	}
	if migrated == legacy {
		t.Fatal("API group migration reused the legacy package cache")
	}
	values := map[string]any{"DOMAIN_URL": "demo.example.test", "global": map[string]any{"panel": map[string]any{"userName": "demo"}}}
	for _, tc := range []struct {
		path, version string
		menus         int
	}{
		{archive, "w7panel.w7.com/v1alpha1", 2},
		{legacy, "w7panel.w7.com/v1alpha1", 4},
		{migrated, "w7panel.com/v1alpha1", 4},
	} {
		objects := renderContractChart(t, tc.path, values)
		menus := contractObjectsOfKind(objects, "MicroApp")
		sites := contractObjectsOfKind(objects, "Site")
		if len(menus) != tc.menus || len(sites) != 1 {
			t.Fatalf("%s: got %d MicroApps and %d Sites", tc.path, len(menus), len(sites))
		}
		for _, obj := range append(menus, sites...) {
			if obj.GetAPIVersion() != tc.version {
				t.Errorf("%s %s: got %q, want %q", obj.GetKind(), obj.GetName(), obj.GetAPIVersion(), tc.version)
			}
		}
		target, _, err := unstructured.NestedString(sites[0].Object, "spec", "target", "apiVersion")
		if err != nil || target != tc.version {
			t.Errorf("Site target = %q, want %q: %v", target, tc.version, err)
		}
		title, _, err := unstructured.NestedString(sites[0].Object, "spec", "siteName")
		if err != nil || title != root.Application.Name {
			t.Errorf("Site name changed to %q: %v", title, err)
		}
	}
}

func TestDynamicPackagePanelAPIGroupPreservesCustomTemplates(t *testing.T) {
	chart := t.TempDir()
	templates := filepath.Join(chart, "templates")
	if err := os.Mkdir(templates, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"microapp.yaml":           "---\napiVersion: w7panel.w7.com/v1alpha1\nkind: MicroApp\nmetadata:\n  name: custom\n",
		"site-register-site.yaml": "apiVersion: w7panel.w7.com/v1alpha1\nkind: Site\nmetadata:\n  name: custom\nspec:\n  target:\n    apiVersion: w7panel.w7.com/v1alpha1\n    kind: AppGroup\n",
	}
	for name, content := range files {
		if err := writeFile(filepath.Join(templates, name), content); err != nil {
			t.Fatal(err)
		}
	}
	opts, err := resolveDynamicHelmPackageOptions(WithPanelAPIGroupMigration())
	if err != nil {
		t.Fatal(err)
	}
	if err := opts.transforms[0](chart); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		assertFileContent(t, filepath.Join(templates, name), []byte(content))
	}
}
