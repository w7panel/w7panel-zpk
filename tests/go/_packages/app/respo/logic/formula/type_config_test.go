package formula

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestRuntimeBaseInfoAcrossVersions(t *testing.T) {
	base := &accessor.FormulaBaseInfoOption{Annotation: map[string]interface{}{"example.org/key": "keep"}}
	f := Formula{Setting: &accessor.FormulaSettingOption{BaseInfo: base}}
	m := logic.Manifest{Application: logic.Application{Type: logic.TraditionApp, Annotation: map[string]interface{}{"w7.cc/image_language": "php", "w7.cc/image_template": "php:{version}", "w7.cc/nginx-gateway": "true", "w7.cc/nginx_vhost_template": "server {}"}}, Platform: logic.Platform{Tradition: &logic.Tradition{Plugins: []logic.TraditionPlugin{{}}}}}
	loaded, err := loadManifest(m, &f)
	if err != nil {
		t.Fatal(err)
	}
	m = *loaded
	if m.Platform.Tradition == nil || len(m.Platform.ContainerV2s) != 1 {
		t.Fatalf("missing platform config: %#v", m.Platform)
	}
	old, image := m.Platform.Tradition, m.Platform.ContainerV2s[0].Image
	if old.ImageLanguage != "php" || image != "php:{version}" || old.NginxGateway == nil || !*old.NginxGateway || old.NginxVhostTemplate != "server {}" {
		t.Fatal(old, image)
	}
	base.Annotation["w7.cc/image_language"] = "old"
	f.Setting = &accessor.FormulaSettingOption{BaseInfo: base}
	disabled := false
	m.Platform.Tradition = &logic.Tradition{NginxGateway: &disabled, ImageLanguage: "java", NginxVhostTemplate: "new"}
	loaded, err = loadManifest(m, &f)
	if err != nil {
		t.Fatal(err)
	}
	m = *loaded
	got := m.Platform.Tradition
	if got.ImageLanguage != "java" || *got.NginxGateway || len(m.Application.Annotation) != 1 || m.Application.Annotation["example.org/key"] != "keep" || len(base.Annotation) != 2 {
		t.Fatal(got, m.Application.Annotation, base.Annotation)
	}
}

func TestNormalizeTypeConfig(t *testing.T) {
	for _, kind := range []string{logic.SystemImageApp, logic.CloudDesktopApp, logic.TraditionApp} {
		t.Run(kind, func(t *testing.T) {
			src := logic.Manifest{Application: logic.Application{Type: kind, Annotation: map[string]interface{}{
				"w7.cc/image_version": "stale", "w7panel.com/image_version": "01,02",
				"w7.cc/image_template": "php:{version}", "w7.cc/image_language": "php",
				"w7.cc/system_image_category": "enterprise-app", "w7.cc/nginx-gateway": "false",
				"sysbox/rootfs-rw-layer": `[{"name":"main","volumeName":"data","path":"root","persistentSpecialMounts":true}]`,
				"custom/key":             "keep",
			}}, Platform: logic.Platform{ContainerV2s: []logic.ContainerV2{{IsInitContainer: true, Image: "prepare"}, {Name: "main", Image: "runtime:{version}"}}}}
			if kind == logic.TraditionApp {
				src.Platform.Tradition = &logic.Tradition{Plugins: []logic.TraditionPlugin{{Identifie: "demo-plugin"}}}
			}
			got, err := loadManifest(src, nil)
			if err != nil {
				t.Fatal(err)
			}
			again, err := loadManifest(*got, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, again) || len(got.Application.Annotation) != 1 || got.Application.Annotation["custom/key"] != "keep" || len(src.Application.Annotation) != 8 {
				t.Fatalf("conversion changed input or was not idempotent: %#v", got)
			}
			if !reflect.DeepEqual(got.Platform.ContainerV2s, src.Platform.ContainerV2s) {
				t.Fatal("existing images were replaced")
			}
			var versions []string
			var root []logic.SysboxRootFS
			switch kind {
			case logic.TraditionApp:
				c := got.Platform.Tradition
				if c.ImageLanguage != "php" || c.NginxGateway == nil || *c.NginxGateway || c.Plugins[0].Identifie != "demo-plugin" {
					t.Fatal(c)
				}
				versions, root = c.ImageVersions, c.RootFS
			case logic.SystemImageApp:
				c := got.Platform.SystemImage
				if c.Category != "enterprise-app" {
					t.Fatal(c)
				}
				versions, root = c.ImageVersions, c.RootFS
			case logic.CloudDesktopApp:
				c := got.Platform.CloudDesktop
				versions, root = c.ImageVersions, c.RootFS
			}
			if !reflect.DeepEqual(versions, []string{"01", "02"}) || len(root) != 1 || root[0].Name != "main" || !root[0].PersistentSpecialMounts {
				t.Fatal(versions, root)
			}
		})
	}
}

func TestNormalizeTypeConfigTraditionRestore(t *testing.T) {
	for _, restore := range []any{nil, "true", true, "false", false} {
		t.Run(fmt.Sprintf("%T-%v", restore, restore), func(t *testing.T) {
			annotations := map[string]any{
				"w7.cc/image_language": "php", "w7panel.com/image_language": "java",
				"w7.cc/nginx-gateway": "false", "custom/key": "keep",
				sysboxRootFSKey: `[{"name":"runtime","volumeName":"site-storage","path":"www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}","persistentSpecialMounts":true}]`,
			}
			if restore != nil {
				annotations["w7.cc/system-reboot-restore"] = restore
			}
			snapshot := maps.Clone(annotations)
			got, err := loadManifest(logic.Manifest{Application: logic.Application{
				Type: logic.TraditionApp, Annotation: annotations,
			}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(annotations, snapshot) || !maps.Equal(got.Application.Annotation, map[string]any{"custom/key": "keep"}) {
				t.Fatalf("source=%v shared=%v", annotations, got.Application.Annotation)
			}
			cfg := got.Platform.Tradition
			if cfg == nil || cfg.ImageLanguage != "java" || cfg.NginxGateway == nil || *cfg.NginxGateway || len(cfg.RootFS) != 1 {
				t.Fatalf("unexpected tradition settings: %#v", cfg)
			}
			root := cfg.RootFS[0]
			if root.Name != "runtime" || root.VolumeName != "site-storage" || root.Path != "www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}" || !root.PersistentSpecialMounts {
				t.Fatalf("unexpected rootfs: %#v", root)
			}
		})
	}
}

func TestPlatformRuntimeOCIManifests(t *testing.T) {
	const raw = `application:
  type: system-image
  annotation: {w7.cc/image_version: '01,02', w7.cc/image_template: 'demo:{version}', example.org/custom: keep}
bindings:
  - name: admin
    menu:
      - {title: demo, is_default: 2}
`
	const untouched = "# keep original YAML\napplication: {type: docker}\n"
	for _, withBaseInfo := range []bool{false, true} {
		root := &Formula{}
		if withBaseInfo {
			root.Setting = &accessor.FormulaSettingOption{BaseInfo: &accessor.FormulaBaseInfoOption{
				Annotation: map[string]any{"w7panel.com/image_version": "03", "example.org/custom": "shared"},
			}}
		}
		files := map[string]string{"manifest.yaml": raw, "child/manifest.yaml": raw, "other/manifest.yaml": untouched}
		original := root.Setting
		if err := prepareOCIManifests(files, root); err != nil {
			t.Fatal(err)
		}
		if root.Setting != original {
			t.Fatal("archiving replaced the source formula settings")
		}
		if files["other/manifest.yaml"] != untouched {
			t.Fatal("unchanged child YAML was rewritten")
		}
		for _, name := range []string{"manifest.yaml", "child/manifest.yaml"} {
			var m logic.Manifest
			if err := yaml.Unmarshal([]byte(files[name]), &m); err != nil {
				t.Fatal(err)
			}
			versions, common := []string{"01", "02"}, "keep"
			if name == "manifest.yaml" && withBaseInfo {
				versions, common = []string{"03"}, "shared"
			}
			if m.Platform.SystemImage == nil || !reflect.DeepEqual(m.Platform.SystemImage.ImageVersions, versions) ||
				len(m.Platform.ContainerV2s) != 1 || m.Platform.ContainerV2s[0].Image != "demo:{version}" ||
				!maps.Equal(m.Application.Annotation, map[string]any{"example.org/custom": common}) {
				t.Fatalf("%s: unexpected archive manifest: %s", name, files[name])
			}
			if len(m.Bindings) != 1 || len(m.Bindings[0].Menu) != 1 || m.Bindings[0].Menu[0].IsDefault != 2 {
				t.Fatalf("stored menu index changed: %v", m.Bindings)
			}
		}
	}
}

func TestManifestAnnotationBoundary(t *testing.T) {
	for _, withSettings := range []bool{false, true} {
		source := map[string]interface{}{
			"w7.cc/parent": "suite", "w7.cc/deny-delete": "true", "addon.w7panel.com/deny-delete": "false",
			"w7.cc/official-app": "true", "w7.cc/lxcfs": "true", "app.w7panel.com/lxcfs": "false",
		}
		snapshot := maps.Clone(source)
		strategy := map[string]interface{}{"w7.cc/require-https": "true", "addon.w7panel.com/require-https": "false", "w7.cc/ssl-redirect": "true", "higress.io/keep": "1"}
		raw := logic.Manifest{Application: logic.Application{Identifie: "demo", Annotation: source}}
		raw.Platform.Ingress = []logic.Ingress{{Routes: []logic.IngressRoute{{Backend: logic.IngressBackend{Strategy: strategy}}}}}
		root := &Formula{}
		if withSettings {
			root.Setting = &accessor.FormulaSettingOption{BaseInfo: &accessor.FormulaBaseInfoOption{Annotation: source}}
			raw.Application.Annotation = nil
		}
		m, err := loadManifest(raw, root)
		if err != nil {
			t.Fatal(err)
		}
		root.Manifest = m
		want := map[string]interface{}{
			"addon.w7panel.com/parent": "suite", "addon.w7panel.com/deny-delete": "false",
			"w7.cc/official-app": "true", "app.w7panel.com/lxcfs": "false",
		}
		if !maps.Equal(m.Application.Annotation, want) || !maps.Equal(root.GetBaseInfo().Annotation, want) || !maps.Equal(source, snapshot) {
			t.Fatal(m.Application.Annotation, root.GetBaseInfo().Annotation, source)
		}
		got := m.Platform.Ingress[0].Routes[0].Backend.Strategy
		if !maps.Equal(got, map[string]interface{}{"addon.w7panel.com/require-https": "false", "addon.w7panel.com/ssl-redirect": "true", "higress.io/keep": "1"}) || len(strategy) != 4 {
			t.Fatal(got, strategy)
		}
	}
}

func TestManifestIgnoresIntermediateNames(t *testing.T) {
	source := map[string]any{"w7panel.com/parent": "suite", "w7panel.com/deny-delete": "true", "w7panel.com/inject-root-ca": "true"}
	loaded, err := loadManifest(logic.Manifest{Application: logic.Application{Annotation: source}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := InstallAnnotations(loaded.Application.Annotation); !maps.Equal(got, source) {
		t.Fatalf("unexpected annotation aliases: %v", got)
	}
}
