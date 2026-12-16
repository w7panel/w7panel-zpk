package formula

import "testing"

func TestRemoteDependencyStoragePathSeparatesSources(t *testing.T) {
	first := remoteDependencyStoragePathForSource(
		"https://zpk-a.example/backend.zip",
		"demo:backend",
		"1.2.3",
		".zip",
	)
	second := remoteDependencyStoragePathForSource(
		"https://zpk-b.example/backend.zip",
		"demo:backend",
		"1.2.3",
		".zip",
	)
	if first == second {
		t.Fatalf("different sources share one storage path: %q", first)
	}
}
