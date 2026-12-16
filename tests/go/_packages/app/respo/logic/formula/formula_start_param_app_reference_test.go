package formula

import (
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestResolveStartParamAppReferencesCopy(t *testing.T) {
	rootParams := []commonlogic.StartParams{
		{Name: "HOST", ModuleName: "app[0]"},
		{Name: "DATABASE", ModuleName: "app[1].DB_NAME"},
		{Name: "OUT_OF_RANGE", ModuleName: "app[3]"},
		{Name: "INVALID", ModuleName: "app[x]"},
	}
	root := &commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "root", Order: 20},
		Platform: commonlogic.Platform{
			StartParams: rootParams,
			Container:   commonlogic.Container{StartParams: append([]commonlogic.StartParams(nil), rootParams...)},
		},
	}
	first := &commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "first-app", Order: 10},
		Platform: commonlogic.Platform{StartParams: []commonlogic.StartParams{
			{Name: "ROOT_URL", ModuleName: "app[1]"},
		}},
	}
	manifests := []*commonlogic.Manifest{root, nil, first}

	sortManifestsByApplicationOrder(manifests)
	resolvedRoot := ResolveStartParamAppReferencesCopy(root.Platform.StartParams, manifests, root.Application.Identifie)
	resolvedContainer := ResolveStartParamAppReferencesCopy(root.Platform.Container.StartParams, manifests, root.Application.Identifie)
	resolvedFirst := ResolveStartParamAppReferencesCopy(first.Platform.StartParams, manifests, first.Application.Identifie)

	if manifests[0] != first || manifests[1] != root || manifests[2] != nil {
		t.Fatalf("manifests were not sorted by application order: %#v", manifests)
	}
	wants := []string{"first-app", "root.DB_NAME", "app[3]", "app[x]"}
	for index, want := range wants {
		if got := resolvedRoot[index].ModuleName; got != want {
			t.Errorf("root start param %d module_name = %q, want %q", index, got, want)
		}
		if got := resolvedContainer[index].ModuleName; got != want {
			t.Errorf("root container start param %d module_name = %q, want %q", index, got, want)
		}
	}
	if got := resolvedFirst[0].ModuleName; got != "root" {
		t.Errorf("first app module_name = %q, want root", got)
	}
	if got := root.Platform.StartParams[0].ModuleName; got != "app[0]" {
		t.Errorf("source manifest module_name was mutated to %q", got)
	}
}

func TestResolveStartParamAppReferencesCopyKeepsStableOrder(t *testing.T) {
	first := &commonlogic.Manifest{Application: commonlogic.Application{Identifie: "first", Order: 0}}
	second := &commonlogic.Manifest{Application: commonlogic.Application{Identifie: "second", Order: 0}}
	manifests := []*commonlogic.Manifest{first, second}

	sortManifestsByApplicationOrder(manifests)

	if manifests[0] != first || manifests[1] != second {
		t.Fatalf("equal application orders must retain their input order: %#v", manifests)
	}
}
