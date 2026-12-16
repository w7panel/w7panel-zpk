package helm

import (
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestBuildShellJobValuesMapsLifecycleHooksAndWeights(t *testing.T) {
	packer := &HelmPack{}
	jobs := packer.buildShellJobValues([]commonlogic.Shell{
		{Type: "pre-install,pre-upgrade"},
		{Type: "pre-install"},
		{Type: "post-install"},
		{Type: "pre-upgrade"},
		{Type: "post-upgrade"},
		{Type: "pre-delete"},
		{Type: "post-delete"},
		{Type: internalPostDeleteShellType},
		{Type: internalFinalPostDeleteShellType},
		{Type: "custom"},
	})

	wantHooks := []string{
		"pre-install,pre-upgrade",
		"pre-install",
		"post-install",
		"pre-upgrade",
		"post-upgrade",
		"pre-delete",
		"post-delete",
		"post-delete",
		"post-delete",
		"custom",
	}
	wantWeights := []int{-6, -7, -3, -7, -3, -7, -1, -2, 0, 0}
	if len(jobs) != len(wantHooks) {
		t.Fatalf("jobs length = %d, want %d", len(jobs), len(wantHooks))
	}
	for index, want := range wantWeights {
		if got := jobs[index]["type"]; got != wantHooks[index] {
			t.Errorf("job %d hook = %v, want %q", index, got, wantHooks[index])
		}
		if got := jobs[index]["weight"]; got != want {
			t.Errorf("job %d weight = %v, want %d", index, got, want)
		}
	}
}
