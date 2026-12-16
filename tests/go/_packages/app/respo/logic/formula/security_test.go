package formula

import (
	"path/filepath"
	"testing"
)

func TestResolveFormulaFilePath(t *testing.T) {
	filesDir := filepath.Join(t.TempDir(), "formula", "files")

	validPath, err := resolveFormulaFilePath(filesDir, "docs/readme.md")
	if err != nil {
		t.Fatalf("valid path rejected: %v", err)
	}
	if !filepath.IsAbs(validPath) || filepath.Dir(filepath.Dir(validPath)) != filesDir {
		t.Fatalf("unexpected resolved path: %s", validPath)
	}

	for _, filename := range []string{"../secret", "../../secret", "\\..\\secret", "/etc/passwd"} {
		if _, err := resolveFormulaFilePath(filesDir, filename); err == nil {
			t.Fatalf("unsafe path accepted: %q", filename)
		}
	}
}
