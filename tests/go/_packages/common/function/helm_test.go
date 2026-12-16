package function

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestZipHelmChartPublishesAtomically(t *testing.T) {
	rootDir := t.TempDir()
	sourceDir := filepath.Join(rootDir, "demo")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 0.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(rootDir, "demo.tgz")
	originalPackage := []byte("previous-complete-package")
	if err := os.WriteFile(outputPath, originalPackage, 0o644); err != nil {
		t.Fatal(err)
	}

	// A special file makes chart creation fail after the temporary archive has
	// been opened. The already-published package must remain untouched.
	if err := os.Symlink("missing-target", filepath.Join(sourceDir, "broken-link")); err != nil {
		t.Fatal(err)
	}
	if err := ZipHelmChart(sourceDir, outputPath); err == nil {
		t.Fatal("ZipHelmChart() error = nil, want special-file error")
	}

	actualPackage, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actualPackage, originalPackage) {
		t.Fatalf("published package changed after failed build: got %q, want %q", actualPackage, originalPackage)
	}
	temporaryPackages, err := filepath.Glob(filepath.Join(rootDir, ".demo.tgz.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(temporaryPackages) != 0 {
		t.Fatalf("temporary packages were not cleaned up: %v", temporaryPackages)
	}
}

func TestZipHelmChartReplacesExistingPackage(t *testing.T) {
	rootDir := t.TempDir()
	sourceDir := filepath.Join(rootDir, "demo")
	if err := os.MkdirAll(filepath.Join(sourceDir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 0.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "templates", "service.yaml"), []byte("apiVersion: v1\nkind: Service\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(rootDir, "demo.tgz")
	if err := os.WriteFile(outputPath, []byte("old-package"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ZipHelmChart(sourceDir, outputPath); err != nil {
		t.Fatal(err)
	}

	unpackedDir := filepath.Join(rootDir, "unpacked")
	if err := UnzipHelmPackage(outputPath, unpackedDir); err != nil {
		t.Fatalf("published package is invalid: %v", err)
	}
	if _, err := os.Stat(filepath.Join(unpackedDir, "Chart.yaml")); err != nil {
		t.Fatalf("published package does not contain Chart.yaml: %v", err)
	}
}
