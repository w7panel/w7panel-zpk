package formula

import (
	"maps"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestLoadedBaseInfoAnnotations(t *testing.T) {
	source := map[string]any{
		"w7.cc/parent": "suite", "w7.cc/image_language": "php",
		"addon.w7panel.com/core-app": "true", "addon.w7panel.com/deny-delete": "true",
		"w7.cc/inject-root-ca": "true", yamlCopyAnnotationKey: "rules",
	}
	stored := &accessor.FormulaSettingOption{BaseInfo: &accessor.FormulaBaseInfoOption{Annotation: source}}
	f := Formula{Setting: stored}
	m, err := loadManifest(logic2.Manifest{Application: logic2.Application{
		Type: logic2.TraditionApp, Annotation: map[string]any{"w7.cc/image_language": "java", "version-only": "value"},
	}}, &f)
	if err != nil {
		t.Fatal(err)
	}
	f.Manifest = m
	if m.Platform.Tradition == nil || m.Platform.Tradition.ImageLanguage != "php" {
		t.Fatalf("lost BaseInfo type configuration: %#v", m.Platform.Tradition)
	}
	want := map[string]any{AddonPrefix + "parent": "suite", "w7panel.com/core-app": "true", "w7panel.com/deny-delete": "true"}
	info := f.GetBaseInfo()
	if !maps.Equal(m.Application.Annotation, want) || !maps.Equal(info.Annotation, want) {
		t.Fatalf("manifest=%v settings=%v", m.Application.Annotation, info.Annotation)
	}
	info.Annotation[AddonPrefix+"parent"] = "edited"
	delete(m.Application.Annotation, AddonPrefix+"parent")
	f.ApplyBaseInfo(m)
	if !maps.Equal(m.Application.Annotation, want) || f.Setting.BaseInfo.Annotation[AddonPrefix+"parent"] != "suite" {
		t.Fatal("applying BaseInfo must reuse the loaded settings and isolate output changes")
	}
	if stored.BaseInfo.Annotation["w7.cc/parent"] != "suite" || source["w7.cc/inject-root-ca"] != "true" || len(source) != 6 {
		t.Fatalf("source settings changed: %v", stored.BaseInfo.Annotation)
	}
}

func TestFormulaApplyBaseInfo(t *testing.T) {
	formula := &Formula{Setting: &accessor.FormulaSettingOption{
		BaseInfo: &accessor.FormulaBaseInfoOption{
			Name:        "shared name",
			Description: "shared description",
			Annotation: map[string]interface{}{
				"channel": "stable", yamlCopyAnnotationKey: "legacy rules",
			},
			InstallOnlyOnce:   true,
			ClusterPrivileged: true,
			RegisterSite:      true,
		},
	}}
	manifest := &logic2.Manifest{Application: logic2.Application{
		Name:        "version name",
		Description: "version description",
	}}

	formula.ApplyBaseInfo(manifest)

	if manifest.Application.Name != "shared name" || manifest.Platform.BaseInfo.Name != "shared name" {
		t.Fatalf("name was not applied: %#v", manifest)
	}
	if manifest.Application.Description != "shared description" || manifest.Platform.BaseInfo.Description != "shared description" {
		t.Fatalf("description was not applied: %#v", manifest)
	}
	if !manifest.Application.InstallOnlyOnce || !manifest.Application.ClusterPrivileged || !manifest.Application.RegisterSite {
		t.Fatalf("properties were not applied: %#v", manifest.Application)
	}
	if _, exists := manifest.Application.Annotation[yamlCopyAnnotationKey]; exists {
		t.Fatalf("yaml_copy annotation was applied: %#v", manifest.Application.Annotation)
	}
	if manifest.Application.Annotation["channel"] != "stable" {
		t.Fatalf("regular annotation was not preserved: %#v", manifest.Application.Annotation)
	}
}

func TestFormulaGetBaseInfoFallsBackToManifest(t *testing.T) {
	formula := &Formula{
		Title: "database title",
		Manifest: &logic2.Manifest{Application: logic2.Application{
			Name:            "legacy name",
			Description:     "legacy description",
			InstallOnlyOnce: true,
			Annotation: map[string]interface{}{
				"channel": "stable", yamlCopyAnnotationKey: "legacy rules",
			},
		}},
	}

	baseInfo := formula.GetBaseInfo()
	if baseInfo.Name != "legacy name" || baseInfo.Description != "legacy description" {
		t.Fatalf("unexpected base info: %#v", baseInfo)
	}
	if !baseInfo.InstallOnlyOnce {
		t.Fatalf("legacy fields were not preserved: %#v", baseInfo)
	}
	if _, exists := baseInfo.Annotation[yamlCopyAnnotationKey]; exists {
		t.Fatalf("default base info contains yaml_copy: %#v", baseInfo.Annotation)
	}
	if baseInfo.Annotation["channel"] != "stable" {
		t.Fatalf("regular annotation was not preserved: %#v", baseInfo.Annotation)
	}
	if _, exists := formula.Manifest.Application.Annotation[yamlCopyAnnotationKey]; !exists {
		t.Fatal("filtering default base info mutated the source manifest")
	}
}

func TestFormulaGetBaseInfoFiltersSavedYAMLCopyAnnotation(t *testing.T) {
	formula := &Formula{Setting: &accessor.FormulaSettingOption{
		BaseInfo: &accessor.FormulaBaseInfoOption{Annotation: map[string]interface{}{
			"channel": "stable", yamlCopyAnnotationKey: "legacy rules",
		}},
	}}

	baseInfo := formula.GetBaseInfo()
	if _, exists := baseInfo.Annotation[yamlCopyAnnotationKey]; exists {
		t.Fatalf("saved base info contains yaml_copy: %#v", baseInfo.Annotation)
	}
	if _, exists := formula.Setting.BaseInfo.Annotation[yamlCopyAnnotationKey]; !exists {
		t.Fatal("filtering saved base info mutated persisted settings")
	}
}
