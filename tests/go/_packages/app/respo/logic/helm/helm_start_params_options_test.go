package helm

import (
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"testing"
)

func TestStartParamsOptionsRenderLiteralEnv(t *testing.T) {
	manifest := contractManifest()
	manifest.Platform.StartParams = []commonlogic.StartParams{
		{Name: "FEATURES", Type: "multiselect", Options: []string{"read", "write"}, ValuesText: "read,write", Unit: "项"},
		{Name: "BODY", Type: "textarea", ValuesText: "first\nsecond"},
	}
	objects := renderContractChart(t, packContractChart(t, manifest), nil)
	deployments := contractObjectsOfKind(objects, "Deployment")
	if len(deployments) != 1 {
		t.Fatalf("deployments=%d", len(deployments))
	}
	containers, _, err := unstructured.NestedSlice(deployments[0].Object, "spec", "template", "spec", "containers")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, container := range containers {
		for _, env := range container.(map[string]interface{})["env"].([]interface{}) {
			entry := env.(map[string]interface{})
			if value, ok := entry["value"].(string); ok {
				found[entry["name"].(string)] = value
			}
		}
	}
	if found["FEATURES"] != "read,write" || found["BODY"] != "first\nsecond" {
		t.Fatalf("env=%#v", found)
	}
}
