package main

import (
	"testing"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"
	"sigs.k8s.io/yaml"
)

// Render the actual PVC and helpers as a dependency, matching the upgrade path.
// The other document templates require Sidecar injection and are outside this test.
func TestDocumentPVCSizeYAML(t *testing.T) {
	for _, size := range []string{"1Gi", "5Gi", "%STORAGE_SIZE%", "@invalid-size", "1Gi\nother: value"} {
		t.Run(size, func(t *testing.T) {
			child, err := loader.Load("charts")
			if err != nil {
				t.Fatal(err)
			}
			var templates []*chart.File
			for _, file := range child.Templates {
				if file.Name == "templates/pvc.yaml" || file.Name == "templates/_helpers.tpl" {
					templates = append(templates, file)
				}
			}
			child.Templates = templates
			parent := &chart.Chart{Metadata: &chart.Metadata{APIVersion: "v2", Name: "zpk", Version: "0.1.0"}}
			parent.SetDependencies(child)
			values, err := chartutil.ToRenderValues(parent, map[string]interface{}{
				child.Name(): map[string]interface{}{"persistence": map[string]interface{}{"size": size}},
			}, chartutil.ReleaseOptions{Name: "zpk", Namespace: "default", IsUpgrade: true, Revision: 2}, chartutil.DefaultCapabilities)
			if err != nil {
				t.Fatal(err)
			}
			rendered, err := engine.Render(parent, values)
			if err != nil {
				t.Fatal(err)
			}
			content, ok := rendered["zpk/charts/w7-zpkdocument/templates/pvc.yaml"]
			if !ok {
				t.Fatal("document PVC was not rendered")
			}
			var pvc struct {
				Spec struct {
					Resources struct {
						Requests map[string]interface{} `json:"requests"`
					} `json:"resources"`
				} `json:"spec"`
			}
			if err := yaml.Unmarshal([]byte(content), &pvc); err != nil {
				t.Fatalf("PVC is invalid YAML: %v\n%s", err, content)
			}
			if got := pvc.Spec.Resources.Requests["storage"]; got != size {
				t.Fatalf("storage = %#v, want %q", got, size)
			}
		})
	}
}
