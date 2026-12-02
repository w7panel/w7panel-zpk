package formula

import (
	"testing"
)

func TestIsFormulaManifestPath(t *testing.T) {
	tests := map[string]bool{
		"manifest.yaml":         true,
		"child/manifest.yaml":   true,
		"MANIFEST.yaml":         false,
		"docs/manifest.yaml.md": false,
		"readme.md":             false,
	}
	for path, expected := range tests {
		if actual := IsFormulaManifestPath(path); actual != expected {
			t.Errorf("IsFormulaManifestPath(%q) = %v, want %v", path, actual, expected)
		}
	}
}

func TestNormalizeFormulaFilePath(t *testing.T) {
	tests := map[string]string{
		"manifest.yaml":          "manifest.yaml",
		"./manifest.yaml":        "manifest.yaml",
		"child/../manifest.yaml": "manifest.yaml",
		`child\manifest.yaml`:    "child/manifest.yaml",
	}
	for filename, expected := range tests {
		actual, err := NormalizeFormulaFilePath(filename)
		if err != nil {
			t.Fatalf("NormalizeFormulaFilePath(%q) returned error: %v", filename, err)
		}
		if actual != expected {
			t.Errorf("NormalizeFormulaFilePath(%q) = %q, want %q", filename, actual, expected)
		}
	}
}

func TestFormulaManifestFilesStayVersionScoped(t *testing.T) {
	depot := &Depot{basePath: t.TempDir()}
	formula := &Formula{Name: "demo", VersionId: 10}
	if err := depot.SaveManifestFile(formula, "manifest.yaml", "manifest"); err != nil {
		t.Fatal(err)
	}
	if err := depot.SaveManifestFile(formula, "child/manifest.yaml", "child manifest"); err != nil {
		t.Fatal(err)
	}
	files, err := depot.GetManifestFileList(formula)
	if err != nil || len(files) != 2 || files["manifest.yaml"] != "manifest" {
		t.Fatalf("unexpected manifest files: %#v, %v", files, err)
	}
	if err := depot.SaveManifestFile(formula, "readme.md", "invalid"); err == nil {
		t.Fatal("manifest writer accepted introduction content")
	}
	files, err = depot.GetManifestFileList(&Formula{Name: "demo", VersionId: 11})
	if err != nil || len(files) != 0 {
		t.Fatalf("manifest files leaked across versions: %#v, %v", files, err)
	}
}
