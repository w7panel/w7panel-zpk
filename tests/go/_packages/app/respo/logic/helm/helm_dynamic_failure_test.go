package helm

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
)

func contractArchive(t *testing.T) string {
	t.Helper()
	chart := packContractChart(t, contractManifest())
	archive := filepath.Join(t.TempDir(), "base.tgz")
	if err := function.ZipHelmChart(chart, archive); err != nil {
		t.Fatal(err)
	}
	return archive
}

func TestDynamicPackageFailureLeavesNoCacheAndCanRetry(t *testing.T) {
	archive := contractArchive(t)
	original, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("transform rejected")
	fail := true
	option := func(options *dynamicHelmPackageOptions) error {
		return options.addTransform("retry-contract", func(dir string) error {
			if err := os.WriteFile(filepath.Join(dir, "partial.txt"), []byte("partial"), 0600); err != nil {
				return err
			}
			if fail {
				return rejected
			}
			return nil
		})
	}
	if path, err := BuildDynamicHelmPackage(archive, option); !errors.Is(err, rejected) || path != "" {
		t.Fatalf("failure = %q, %v", path, err)
	}
	entries, err := os.ReadDir(filepath.Dir(archive))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "base.tgz" {
		t.Fatalf("failed build leaked cache or work directory: %v", entries)
	}
	fail = false
	path, err := BuildDynamicHelmPackage(archive, option)
	if err != nil {
		t.Fatal(err)
	}
	objects := renderContractChart(t, path, nil)
	if len(contractObjectsOfKind(objects, "Deployment")) != 1 {
		t.Fatal("retry archive did not render a Deployment")
	}
	after, err := os.ReadFile(archive)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatalf("base package changed: %v", err)
	}
}

func TestDynamicPackageConcurrentRequestsSharePublishedArchive(t *testing.T) {
	archive := contractArchive(t)
	var calls atomic.Int32
	option := func(options *dynamicHelmPackageOptions) error {
		return options.addTransform("concurrency-contract", func(string) error { calls.Add(1); return nil })
	}
	const count = 12
	paths := make([]string, count)
	errors := make([]error, count)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range paths {
		wg.Add(1)
		go func(i int) { defer wg.Done(); <-start; paths[i], errors[i] = BuildDynamicHelmPackage(archive, option) }(i)
	}
	close(start)
	wg.Wait()
	for i := range paths {
		if errors[i] != nil || paths[i] == "" || paths[i] != paths[0] {
			t.Fatalf("request %d = %q, %v", i, paths[i], errors[i])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("transform executed %d times", calls.Load())
	}
	if len(contractObjectsOfKind(renderContractChart(t, paths[0], nil), "Deployment")) != 1 {
		t.Fatal("published archive is not renderable")
	}
}

func TestDynamicPackageRejectsInvalidInputs(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "invalid.tgz")
	if err := os.WriteFile(archive, []byte("invalid archive"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{archive, archive + ".missing"} {
		if got, err := BuildDynamicHelmPackage(path); err == nil || got != "" {
			t.Fatalf("invalid input = %q, %v", got, err)
		}
	}
	rejected := errors.New("option rejected")
	if got, err := BuildDynamicHelmPackage(archive, func(*dynamicHelmPackageOptions) error { return rejected }); !errors.Is(err, rejected) || got != "" {
		t.Fatalf("invalid option = %q, %v", got, err)
	}
}
