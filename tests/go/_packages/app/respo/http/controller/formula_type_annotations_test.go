package controller

import (
	"maps"
	"slices"
	"testing"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestFormulaInfoTypeAnnotations(t *testing.T) {
	for _, tc := range []struct {
		kind string
		keys []string
	}{
		{logic.TraditionApp, []string{"image_language", "image_template", "image_version", "nginx_vhost_template", "nginx-gateway", "system-reboot-restore", "tradition-tool-restart-revision"}},
		{logic.SystemImageApp, []string{"system_image_category", "image_version"}},
		{logic.CloudDesktopApp, []string{"image_version"}},
		{logic.GatewayPluginApp, []string{"plugin-support-global", "plugin-support-rule", "plugin-enabled", "plugin-microapp"}},
		{logic.PluginApp, []string{"image_template", "image_language", "image_version", "plugin-support-global"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			common := map[string]interface{}{"example.org/image_version": "custom", "w7.cc/core-app": "true", "w7.cc/parent": "suite", "w7.cc/custom": "keep"}
			source := maps.Clone(common)
			for _, name := range tc.keys {
				source["w7.cc/"+name] = "legacy"
			}
			if tc.kind != logic.GatewayPluginApp {
				source["sysbox/rootfs-rw-layer"] = `[{"name":"main","volumeName":"data","path":"root"}]`
			}
			manifest := logic.Manifest{Application: logic.Application{Type: tc.kind, Annotation: maps.Clone(source)}}
			data, err := yaml.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := formulalogic.ParseFormulaManifest(string(data), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, full := range []bool{false, true} {
				var got logic.Manifest
				if err := yaml.Unmarshal([]byte(marshalFormulaInfoManifest(*loaded, full)), &got); err != nil {
					t.Fatal(err)
				}
				want := map[string]interface{}{"example.org/image_version": "custom", "addon.w7panel.com/core-app": "true", "addon.w7panel.com/parent": "suite", "w7.cc/custom": "keep"}
				if tc.kind == logic.TraditionApp && (got.Platform.Tradition == nil || got.Platform.Tradition.ImageLanguage != "legacy" || got.Platform.Tradition.ImageVersions[0] != "legacy") {
					t.Fatal("missing tradition settings")
				}
				if tc.kind == logic.SystemImageApp && (got.Platform.SystemImage == nil || got.Platform.SystemImage.Category != "legacy") {
					t.Fatal("missing system image settings")
				}
				if tc.kind == logic.CloudDesktopApp && (got.Platform.CloudDesktop == nil || got.Platform.CloudDesktop.ImageVersions[0] != "legacy") {
					t.Fatal("missing desktop settings")
				}
				if !maps.Equal(got.Application.Annotation, want) || !maps.Equal(manifest.Application.Annotation, source) {
					t.Fatalf("full=%v got=%v source=%v", full, got.Application.Annotation, manifest.Application.Annotation)
				}
			}
		})
	}
}

func TestFormulaInfoLegacyVersionRoundTrip(t *testing.T) {
	const raw = `application:
  type: tradition
  identifie: demo-php
  annotation:
    w7.cc/image_language: php
    w7.cc/image_template: 'php:{version}'
    w7.cc/image_version: '7.4'
platform:
  tradition:
    plugins:
    - identifie: demo-plugin
`
	base := &accessor.FormulaBaseInfoOption{Annotation: map[string]interface{}{
		"w7panel.com/image_version": "8.2,8.3", "w7panel.com/nginx-gateway": "false", "example.org/common": "keep",
	}}
	root := &formulalogic.Formula{Setting: &accessor.FormulaSettingOption{BaseInfo: base}}
	loaded, err := formulalogic.ParseFormulaManifest(raw, root)
	if err != nil {
		t.Fatal(err)
	}
	root.Manifest = loaded
	if len(root.GetBaseInfo().Annotation) != 1 || len(base.Annotation) != 3 {
		t.Fatal("settings leaked type metadata or mutated the stored settings")
	}
	for _, full := range []bool{false, true} {
		payload := marshalFormulaInfoManifest(*loaded, full)
		var got logic.Manifest
		if err := yaml.Unmarshal([]byte(payload), &got); err != nil {
			t.Fatal(err)
		}
		config := got.Platform.Tradition
		if config == nil || config.ImageLanguage != "php" || !slices.Equal(config.ImageVersions, []string{"8.2", "8.3"}) || config.NginxGateway == nil || *config.NginxGateway || len(config.Plugins) != 1 || len(got.Platform.ContainerV2s) != 1 || got.Platform.ContainerV2s[0].Image != "php:{version}" {
			t.Fatal(payload)
		}
		if len(got.Application.Annotation) != 1 || got.Application.Annotation["example.org/common"] != "keep" {
			t.Fatal(payload)
		}
		config.ImageVersions = []string{"8.4"}
		root.ApplyBaseInfo(&got)
		saved, err := yaml.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		reloaded, err := formulalogic.ParseFormulaManifest(string(saved), root)
		if err != nil || !slices.Equal(reloaded.Platform.Tradition.ImageVersions, []string{"8.4"}) || len(reloaded.Application.Annotation) != 1 {
			t.Fatalf("saved settings overwritten: %v %s", err, saved)
		}
	}
}
