package controller

import (
	"encoding/json"
	"fmt"
	"maps"
	"testing"

	formula "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestFormulaInfoInstallAnnotations(t *testing.T) {
	const key = "addon.w7panel.com/app-attribute"
	original := map[string]interface{}{
		"w7.cc/custom":   "keep",
		"w7.cc/core-app": true, "w7.cc/deny-delete": "true", "w7.cc/official-app": "false",
		"w7.cc/image_version": "old", "w7panel.com/image_version": "new", "w7.cc/parent": "suite", "w7.cc/inject-root-ca": "true", "example.org/custom": "keep",
	}
	reserved := map[string]interface{}{}
	for _, prefix := range []string{"addon.w7panel.com/", "w7panel.com/", "w7.cc/"} {
		reserved[prefix+"ticket"] = "untrusted"
		reserved[prefix+"panel-install-url"] = "https://untrusted.example"
		reserved[prefix+"notify-installed"] = true
	}
	maps.Copy(original, reserved)
	raw, err := yaml.Marshal(logic.Manifest{Application: logic.Application{Identifie: "old", Annotation: maps.Clone(original)}})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := formula.ParseFormulaManifest(string(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	before := maps.Clone(manifest.Application.Annotation)
	for key, value := range reserved {
		if before[key] != value {
			t.Fatalf("manifest load changed %s", key)
		}
	}
	read := func(complete bool) map[string]interface{} {
		t.Helper()
		var dst logic.Manifest
		if err := yaml.Unmarshal([]byte(marshalFormulaInfoManifest(*manifest, complete)), &dst); err != nil {
			t.Fatal(err)
		}
		return dst.Application.Annotation
	}
	want := map[string]interface{}{
		"w7.cc/custom": "keep", "w7.cc/official-app": "false", "example.org/custom": "keep",
		"w7panel.com/core-app": "true", "w7panel.com/deny-delete": "true", "addon.w7panel.com/parent": "suite",
		"w7panel.com/image_version": "new", "app.w7panel.com/inject-root-ca": "true",
	}
	// ZPK formats declaration values. The panel owns the actual installation callback.
	for key, value := range reserved {
		want[key] = fmt.Sprint(value)
	}
	if got := read(false); !maps.Equal(got, want) {
		t.Fatalf("installation metadata = %#v", got)
	}
	if got := read(true); !maps.Equal(got, before) || !maps.Equal(manifest.Application.Annotation, before) {
		t.Fatalf("full manifest or source changed: %#v", got)
	}
	mixed := map[string]interface{}{key: `["other"]`, "w7panel.com/core-app": "true", "addon.w7panel.com/official-app": "true"}
	got := formula.InstallAnnotations(mixed)
	if got[key] != `["other"]` || got["w7panel.com/core-app"] != "true" || got["addon.w7panel.com/official-app"] != "true" || !maps.Equal(got, formula.InstallAnnotations(got)) {
		t.Fatal(got)
	}
	mixed[key] = "invalid"
	if !maps.Equal(mixed, formula.InstallAnnotations(mixed)) {
		t.Fatal("invalid input lost its legacy switches")
	}
}

func TestInstallAnnotationPrefixPrecedence(t *testing.T) {
	original := map[string]any{
		"w7.cc/parent": "old", "addon.w7panel.com/parent": "current",
		"w7.cc/core-app": "true", "addon.w7panel.com/core-app": "true", "w7panel.com/core-app": "false",
		"addon.w7panel.com/deny-delete": "true", "w7panel.com/deny-delete": "",
		"w7.cc/inject-root-ca": "true", "app.w7panel.com/inject-root-ca": "false",
		"addon.w7panel.com/app-attribute": `["custom"]`,
		"w7.cc/lxcfs":                     "true", "w7.cc/root-ca-bundle-image": "custom", "w7.cc/create-pod": "false",
	}
	want := map[string]any{
		"addon.w7panel.com/parent": "current", "app.w7panel.com/inject-root-ca": "false",
		"addon.w7panel.com/app-attribute": `["custom"]`,
		"app.w7panel.com/lxcfs":           "true", "app.w7panel.com/root-ca-bundle-image": "custom", "app.w7panel.com/create-pod": "false",
	}
	data, err := yaml.Marshal(logic.Manifest{Application: logic.Application{Identifie: "demo", Annotation: original}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := formula.ParseFormulaManifest(string(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := formula.InstallAnnotations(m.Application.Annotation); !maps.Equal(got, want) || !maps.Equal(got, formula.InstallAnnotations(got)) {
		t.Fatal(got)
	}
}

func TestInstallAnnotationBooleansDecodeAsPanelStrings(t *testing.T) {
	manifest := logic.Manifest{Application: logic.Application{Annotation: map[string]any{
		"w7.cc/official-app": true, "addon.w7panel.com/official-app": false, "app.w7panel.com/create-pod": false,
	}}}
	// The panel converts YAML to JSON before decoding annotations into map[string]string.
	data, err := yaml.YAMLToJSON([]byte(marshalFormulaInfoManifest(manifest, false)))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Application struct {
			Annotation map[string]string `json:"annotation"`
		} `json:"application"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"w7.cc/official-app": "true", "addon.w7panel.com/official-app": "false", "app.w7panel.com/create-pod": "false"}
	if !maps.Equal(decoded.Application.Annotation, want) {
		t.Fatal(decoded.Application.Annotation)
	}
	var complete logic.Manifest
	if err := yaml.Unmarshal([]byte(marshalFormulaInfoManifest(manifest, true)), &complete); err != nil || !maps.Equal(complete.Application.Annotation, manifest.Application.Annotation) {
		t.Fatalf("full manifest annotations changed: %v, %v", complete.Application.Annotation, err)
	}
}
