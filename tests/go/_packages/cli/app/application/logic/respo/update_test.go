package respo

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	clicommon "github.com/w7panel/w7panel-zpk/cli/app/application/logic/common"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func editableApp(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	packageWrite(t, root, "manifest.yaml", `application:
  identifie: demo
  type: docker
  name: original
platform:
  depends:
    - identifie: admin
      type: in
  helm:
    chartName: ./apps/demo/assets/helm
source:
  type: zip
  url: ./apps/demo/assets/backend
future:
  keep: true
  remove: old
  list: [first, second]
`)
	packageWrite(t, root, "apps/admin/manifest.yaml", "application:\n  identifie: admin\n  type: docker\nweb:\n  type: zip\n  url: ./assets/frontend\n")
	packageWrite(t, root, "apps/demo/assets/backend/config/config.php", "original backend")
	packageWrite(t, root, "apps/demo/assets/backend/.env", "LOCAL_MODE=demo")
	packageWrite(t, root, "apps/demo/assets/backend/bin/start", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(root, "apps/demo/assets/backend/bin/start"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "apps/demo/assets/backend/empty"), 0755); err != nil {
		t.Fatal(err)
	}
	packageWrite(t, root, "apps/admin/assets/frontend/index.html", "original frontend")
	packageWrite(t, root, "apps/demo/assets/helm/demo/Chart.yaml", "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	packageWrite(t, root, "apps/demo/assets/helm/demo/values.yaml", "replicas: 1\n")
	packageWrite(t, root, "apps/demo/assets/helm/demo/.helmignore", "*.bak\n")
	packageWrite(t, root, "README.md", "editable application")
	return root
}

func assertFile(t *testing.T, root, name, want string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil || string(content) != want {
		t.Fatalf("%s: got %q, want %q, error %v", name, content, want, err)
	}
}

func TestEditableDirectoriesRoundTripStableAndIncremental(t *testing.T) {
	server, fixture := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true, Version: "1.2.3"}
	session := registrySession(t, host)
	root := editableApp(t)
	manifestBefore, _ := os.ReadFile(filepath.Join(root, "manifest.yaml"))
	_, err := Push(context.Background(), target, session, root, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	firstUploads := fixture.uploadCount()
	if firstUploads == 0 {
		t.Fatal("first push uploaded no content")
	}
	destination := filepath.Join(t.TempDir(), "pulled")
	if _, err = Pull(context.Background(), target, clicommon.Session{}, destination); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"apps/demo/assets/backend/config/config.php", "apps/demo/assets/backend/.env",
		"apps/demo/assets/backend/bin/start", "apps/admin/assets/frontend/index.html",
		"apps/demo/assets/helm/demo/Chart.yaml", "apps/demo/assets/helm/demo/values.yaml",
		"apps/demo/assets/helm/demo/.helmignore", "README.md",
	} {
		before, _ := os.ReadFile(filepath.Join(root, name))
		assertFile(t, destination, name, string(before))
	}
	info, err := os.Stat(filepath.Join(destination, "apps/demo/assets/backend/bin/start"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("executable mode lost: %v, %v", info, err)
	}
	if info, err = os.Stat(filepath.Join(destination, "apps/demo/assets/backend/empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory lost: %v", err)
	}
	// Local mtimes do not change compressed bytes or prevent repository reuse.
	stamp := time.Now().Add(5 * time.Hour)
	if err = os.Chtimes(filepath.Join(destination, "apps/demo/assets/helm/demo/values.yaml"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	repeated, err := Push(context.Background(), target, session, destination, false, io.Discard)
	// OCI manifests have a creation timestamp; reuse concerns the content blobs.
	if err != nil || fixture.uploadCount() != firstUploads {
		t.Fatalf("unstable round trip: %+v, %v", repeated, err)
	}
	packageWrite(t, destination, "apps/admin/assets/frontend/index.html", "new frontend")
	updated, err := Push(context.Background(), target, session, destination, false, io.Discard)
	if err != nil || fixture.uploadCount() != firstUploads+2 {
		t.Fatalf("attachment-level increment: %+v, %v", updated, err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "manifest.yaml"))
	if !bytes.Equal(after, manifestBefore) {
		t.Fatal("push rewrote local manifest")
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	var manifest v1.Manifest
	if err = json.Unmarshal(fixture.manifests[updated.Digest], &manifest); err != nil {
		t.Fatal(err)
	}
	for _, layer := range manifest.Layers {
		if strings.Contains(layer.Annotations[v1.AnnotationTitle], "index.html") || strings.Contains(layer.Annotations[v1.AnnotationTitle], "values.yaml") {
			t.Fatal("directory member leaked into standalone OCI layer")
		}
		if layer.MediaType == commonlogic.MediaTypeFilesJson {
			if bytes.Contains(fixture.blobs[layer.Digest.String()], []byte("./assets/frontend")) {
				t.Fatal("local directory leaked into runtime files.json")
			}
		}
	}
}

func TestDirectoryHelmPackageLoadsWithHelm(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("Helm is unavailable; ZIP/TGZ round-trip tests still cover archive content")
	}
	pkg, err := pack(editableApp(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range pkg.Resources {
		if !strings.HasPrefix(resource.Descriptor.MediaType, commonlogic.MediaTypeHelmZip) {
			continue
		}
		output, err := exec.Command(helm, "show", "chart", resource.Path).CombinedOutput()
		if err != nil || !strings.Contains(string(output), "name: demo") || !strings.Contains(string(output), "version: 1.0.0") {
			t.Fatalf("generated TGZ cannot be read by Helm: %s, %v", output, err)
		}
		if output, err = exec.Command(helm, "template", "demo", resource.Path).CombinedOutput(); err != nil {
			t.Fatalf("generated TGZ cannot be rendered by Helm: %s, %v", output, err)
		}
		return
	}
	t.Fatal("Helm attachment missing")
}

func TestUpdateKeepsExecutableModeAndRollsBackCommitFailure(t *testing.T) {
	root := editableApp(t)
	input := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(input, []byte("new script"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(UpdateOptions{Directory: root, Kind: "backend", File: input, Target: "bin/start"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root, "apps/demo/assets/backend/bin/start"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("target permissions changed: %v, %v", info, err)
	}
	stage := t.TempDir()
	backup := filepath.Join(t.TempDir(), "backup")
	packageWrite(t, root, "existing.txt", "original")
	packageWrite(t, root, "blocked", "parent is a file")
	packageWrite(t, stage, "existing.txt", "replacement")
	packageWrite(t, stage, "blocked/child.txt", "cannot commit")
	if err = commitUpdate(root, stage, backup, []string{"existing.txt", "blocked/child.txt"}); err == nil {
		t.Fatal("expected destination filesystem failure")
	}
	assertFile(t, root, "existing.txt", "original")
	assertFile(t, root, "blocked", "parent is a file")
}

func TestExtractedAttachmentsShareResourceLimits(t *testing.T) {
	root := t.TempDir()
	packageArchive(t, root, "file.zip", "frontend", "content")
	budget := &extractionBudget{size: maxExpandedSize}
	if err := unpackAttachment(filepath.Join(root, "file.zip"), filepath.Join(root, "output"), attachmentFields[0], budget); err == nil {
		t.Fatal("aggregate expanded content limit was ignored")
	}
}

func TestUpdateAttachmentFilesAndWholePackages(t *testing.T) {
	for _, tt := range []struct{ kind, app, target, relative, original string }{
		{"backend", "", "config/config.php", "apps/demo/assets/backend", "original backend"},
		{"frontend", "admin", "index.html", "apps/admin/assets/frontend", "original frontend"},
		{"helm", "demo", "demo/values.yaml", "apps/demo/assets/helm", "replicas: 1\n"},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			root := editableApp(t)
			input := filepath.Join(t.TempDir(), "replacement")
			if err := os.WriteFile(input, []byte("updated"), 0644); err != nil {
				t.Fatal(err)
			}
			options := UpdateOptions{Directory: root, Kind: tt.kind, App: tt.app, File: input, Target: tt.target}
			manifestBefore, _ := os.ReadFile(filepath.Join(root, "manifest.yaml"))
			if _, err := Update(options); err != nil {
				t.Fatal(err)
			}
			assertFile(t, root, tt.relative+"/"+tt.target, "updated")
			assertFile(t, root, "manifest.yaml", string(manifestBefore))
			options.Target = "new/sub/file.txt"
			if _, err := Update(options); err == nil {
				t.Fatal("missing target was silently created")
			}
			options.Create = true
			if _, err := Update(options); err != nil {
				t.Fatal(err)
			}
			assertFile(t, root, tt.relative+"/new/sub/file.txt", "updated")
			inputDir := t.TempDir()
			packageWrite(t, inputDir, "fresh.txt", "whole replacement")
			options.Dir, options.File, options.Target, options.Create = inputDir, "", "", false
			if _, err := Update(options); err != nil {
				t.Fatal(err)
			}
			assertFile(t, root, tt.relative+"/fresh.txt", "whole replacement")
			for _, old := range []string{tt.target, "new/sub/file.txt"} {
				if _, err := os.Stat(filepath.Join(root, tt.relative, old)); !os.IsNotExist(err) {
					t.Fatalf("stale file survived whole update: %s", old)
				}
			}
			assertFile(t, root, "README.md", "editable application")
		})
	}
}

func TestUpdateManifestDoesNotRepackOrRevalidateEntireProject(t *testing.T) {
	root := editableApp(t)
	if _, err := Update(UpdateOptions{Directory: root, Kind: "manifest", Patch: `{"source":{"url":"./apps/demo/assets/missing"}}`}); err != nil {
		t.Fatal(err)
	}
	if _, err := pack(root, t.TempDir()); err == nil {
		t.Fatal("push packing must report a missing attachment directory")
	}
}

func TestUpdateManifestMergeJSONAndFullReplacement(t *testing.T) {
	root := editableApp(t)
	patchFile := filepath.Join(t.TempDir(), "patch.yaml")
	if err := os.WriteFile(patchFile, []byte("application:\n  name: updated\nfuture:\n  remove: null\n  list: [only]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(UpdateOptions{Directory: root, Kind: "manifest", PatchFile: patchFile}); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(root, "manifest.yaml"))
	raw, _, err := commonlogic.ReadManifest(content)
	if err != nil {
		t.Fatal(err)
	}
	future := commonlogic.ManifestObject(raw, "future")
	if commonlogic.ManifestString(raw, "application", "name") != "updated" || future["keep"] != true || future["remove"] != nil || !reflect.DeepEqual(future["list"], []interface{}{"only"}) {
		t.Fatalf("wrong merge semantics: %s", content)
	}
	patch := `[{"op":"test","path":"/future/list/0","value":"only"},{"op":"replace","path":"/future/list/0","value":"changed"},{"op":"copy","from":"/future/list/0","path":"/future/copied"},{"op":"move","from":"/future/copied","path":"/future/moved"},{"op":"add","path":"/future/list/-","value":"added"},{"op":"remove","path":"/future/keep"}]`
	if _, err = Update(UpdateOptions{Directory: root, Kind: "manifest", PatchType: "json", Patch: patch}); err != nil {
		t.Fatal(err)
	}
	content, _ = os.ReadFile(filepath.Join(root, "manifest.yaml"))
	raw, _, _ = commonlogic.ReadManifest(content)
	future = commonlogic.ManifestObject(raw, "future")
	if future["moved"] != "changed" || future["keep"] != nil || !reflect.DeepEqual(future["list"], []interface{}{"changed", "added"}) {
		t.Fatalf("wrong JSON Patch semantics: %s", content)
	}
	// Explicit child selection and complete YAML replacement use the same command.
	replacement := filepath.Join(t.TempDir(), "manifest.yaml")
	child := "application:\n  identifie: admin\n  type: docker\n  name: replaced\nweb:\n  type: zip\n  url: ./assets/frontend\n"
	if err = os.WriteFile(replacement, []byte(child), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = Update(UpdateOptions{Directory: root, App: "admin", Kind: "manifest", File: replacement}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "apps/admin/manifest.yaml", child)
}

func TestUpdateRejectsInvalidChangesWithoutTouchingOriginals(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options UpdateOptions
	}{
		{"identifier", UpdateOptions{Kind: "manifest", Patch: `{"application":{"identifie":"other"}}`}},
		{"JSON test", UpdateOptions{Kind: "manifest", PatchType: "json", Patch: `[{"op":"test","path":"/application/name","value":"wrong"}]`}},
		{"traversal", UpdateOptions{Kind: "backend", Target: "../../outside", File: "input"}},
		{"ZIP is not a directory", UpdateOptions{Kind: "frontend", App: "admin", Dir: "input"}},
		{"TGZ is not a directory", UpdateOptions{Kind: "helm", Dir: "input"}},
		{"child backend", UpdateOptions{Kind: "backend", App: "admin", File: "input"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := editableApp(t)
			before, _ := os.ReadFile(filepath.Join(root, "manifest.yaml"))
			opts := tt.options
			opts.Directory = root
			if opts.Dir != "" {
				opts.Dir = filepath.Join(t.TempDir(), "input.zip")
				packageArchive(t, filepath.Dir(opts.Dir), "input.zip", "frontend", "content")
			}
			if opts.File != "" {
				opts.File = filepath.Join(t.TempDir(), "bad")
				if err := os.WriteFile(opts.File, []byte("not an archive"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Update(opts); err == nil {
				t.Fatal("invalid update accepted")
			}
			assertFile(t, root, "manifest.yaml", string(before))
			assertFile(t, root, "apps/demo/assets/backend/config/config.php", "original backend")
			assertFile(t, root, "apps/admin/assets/frontend/index.html", "original frontend")
			assertFile(t, root, "apps/demo/assets/helm/demo/values.yaml", "replicas: 1\n")
		})
	}
}

func TestUpdateImportsDirectoryForRemoteAttachment(t *testing.T) {
	root := editableApp(t)
	packageWrite(t, root, "apps/admin/manifest.yaml", "application:\n  identifie: admin\n  type: helm\nplatform:\n  helm:\n    repository: https://charts.example\n    chartName: remote\n    version: 1.0.0\n    kv:\n      - name: replicas\n        value: '2'\n")
	inputDir := t.TempDir()
	packageWrite(t, inputDir, "demo/values.yaml", "replicas: 3")
	if _, err := Update(UpdateOptions{Directory: root, Kind: "helm", App: "admin", Dir: inputDir}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "apps/admin/assets/helm/demo/values.yaml", "replicas: 3")
	content, _ := os.ReadFile(filepath.Join(root, "apps/admin/manifest.yaml"))
	raw, _, _ := commonlogic.ReadManifest(content)
	if commonlogic.ManifestString(raw, "platform.helm", "repository") != "" || commonlogic.ManifestString(raw, "platform.helm", "chartName") != "./assets/helm" || commonlogic.ManifestObject(raw, "platform.helm")["kv"] == nil {
		t.Fatalf("Helm directory import: %s", content)
	}
}

func TestAttachmentExtractionRejectsTraversalLinksAndDuplicates(t *testing.T) {
	for _, kind := range []string{"backend", "frontend", "helm"} {
		for _, bad := range []string{"../outside", "/absolute", "link", "duplicate"} {
			t.Run(kind+"/"+bad, func(t *testing.T) {
				root := t.TempDir()
				archive := filepath.Join(root, "archive")
				file, err := os.Create(archive)
				if err != nil {
					t.Fatal(err)
				}
				field := attachmentFields[0]
				for _, item := range attachmentFields {
					if item.kind == kind {
						field = item
					}
				}
				if kind == "helm" {
					gz := gzip.NewWriter(file)
					tw := tar.NewWriter(gz)
					header := &tar.Header{Name: bad, Mode: 0644, Size: 1}
					if bad == "link" {
						header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, "../outside", 0
					}
					if err = tw.WriteHeader(header); err != nil {
						t.Fatal(err)
					}
					if header.Size != 0 {
						tw.Write([]byte("x"))
					}
					if bad == "duplicate" {
						tw.WriteHeader(header)
						tw.Write([]byte("y"))
					}
					tw.Close()
					gz.Close()
				} else {
					zw := zip.NewWriter(file)
					header := &zip.FileHeader{Name: bad}
					if bad == "link" {
						header.SetMode(os.ModeSymlink | 0777)
					}
					w, err := zw.CreateHeader(header)
					if err != nil {
						t.Fatal(err)
					}
					w.Write([]byte("x"))
					if bad == "duplicate" {
						duplicate := *header
						w, err = zw.CreateHeader(&duplicate)
						if err != nil {
							t.Fatal(err)
						}
						w.Write([]byte("y"))
					}
					zw.Close()
				}
				file.Close()
				if err = unpackAttachment(archive, filepath.Join(root, "output"), field, &extractionBudget{}); err == nil {
					t.Fatal("unsafe archive accepted")
				}
				if _, err = os.Stat(filepath.Join(root, "outside")); !os.IsNotExist(err) {
					t.Fatal("extraction escaped target")
				}
			})
		}
	}
}
