package formula

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestGetFrontendZipFileContentSupportsImportedChildVersion(t *testing.T) {
	basePath := t.TempDir()
	zipPath := filepath.Join(basePath, "child.zip")
	writeFrontendTestZip(t, zipPath, "assets/app.js", "child-content")

	depot := &Depot{basePath: basePath}
	formula := &Formula{
		Name: "parent",
		WebZipPaths: map[string]string{
			"child-app": "child.zip",
		},
		AllManifest: []*commonlogic.Manifest{
			{Application: commonlogic.Application{Identifie: "parent", Version: "2.0.0"}},
			{Application: commonlogic.Application{Identifie: "child-app", Version: "1.2.3"}},
		},
	}

	content, err := depot.GetFrontendZipFileContent(formula, "child_app", "assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "child-content" {
		t.Fatalf("content = %q, want %q", content, "child-content")
	}
}

func TestGetFrontendZipFileContentKeepsRootCompatibility(t *testing.T) {
	basePath := t.TempDir()
	zipPath := filepath.Join(basePath, "parent.zip")
	writeFrontendTestZip(t, zipPath, "index.html", "root-content")

	depot := &Depot{basePath: basePath}
	formula := &Formula{
		Name:        "parent",
		WebZipPaths: map[string]string{"parent": "parent.zip"},
		AllManifest: []*commonlogic.Manifest{
			{Application: commonlogic.Application{Identifie: "parent", Version: "2.0.0"}},
		},
	}

	content, err := depot.GetFrontendZipFileContent(formula, "parent", "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "root-content" {
		t.Fatalf("content = %q, want %q", content, "root-content")
	}
}

func TestGetFrontendZipFileContentRejectsMissingChildPackage(t *testing.T) {
	formula := &Formula{Name: "parent", WebZipPaths: map[string]string{}}

	_, err := (&Depot{}).GetFrontendZipFileContent(formula, "child", "index.html")
	if !errors.Is(err, ErrFrontendPackageNotFound) {
		t.Fatalf("error = %v, want ErrFrontendPackageNotFound", err)
	}
}

func writeFrontendTestZip(t *testing.T, zipPath, name, content string) {
	t.Helper()

	file, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
