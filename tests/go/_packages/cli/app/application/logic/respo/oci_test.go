package respo

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	clicommon "github.com/w7panel/w7panel-zpk/cli/app/application/logic/common"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func readArchiveContent(t *testing.T, data []byte) string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range reader.File {
		if entry.Name != "content.txt" {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	t.Fatal("missing content.txt in archive")
	return ""
}

// A local Distribution fixture exercises the actual ORAS upload, tag and fetch
// protocol, including blob mounting, upload fallback and immutable blobs.
type appRegistryFixture struct {
	mu           sync.Mutex
	uploads      int
	mounts       int
	disableMount bool
	mountStatus  int
	blobs        map[string][]byte
	manifests    map[string][]byte
	tags         map[string]string
}

func (fixture *appRegistryFixture) uploadCount() int {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	return fixture.uploads
}

func newAppRegistryFixture(t *testing.T) (*httptest.Server, *appRegistryFixture) {
	t.Helper()
	fixture := &appRegistryFixture{blobs: map[string][]byte{}, manifests: map[string][]byte{}, tags: map[string]string{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	return server, fixture
}

func TestAppPushAutoPublishAnnotation(t *testing.T) {
	for _, publish := range []bool{false, true} {
		t.Run(fmt.Sprint(publish), func(t *testing.T) {
			server, fixture := newAppRegistryFixture(t)
			host := strings.TrimPrefix(server.URL, "http://")
			target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
			directory := exampleApp(t)
			before, err := os.ReadFile(filepath.Join(directory, "manifest.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			result, err := Push(context.Background(), target, registrySession(t, host), directory, publish, &output)
			if err != nil {
				t.Fatal(err)
			}
			var manifest v1.Manifest
			if err = json.Unmarshal(fixture.manifests[result.Digest], &manifest); err != nil {
				t.Fatal(err)
			}
			if got := manifest.Annotations["w7.cc/auto_publish"] == "true"; got != publish {
				t.Fatalf("auto_publish = %v, want %v", got, publish)
			}
			if _, exists := fixture.tags["latest"]; exists {
				t.Fatal("push created a latest tag")
			}
			if strings.Contains(output.String(), "已携带版本发布请求") != publish {
				t.Fatalf("unexpected output: %s", output.String())
			}
			after, err := os.ReadFile(filepath.Join(directory, "manifest.yaml"))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("push changed local manifest: %v", err)
			}
		})
	}
}

func (fixture *appRegistryFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	w.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/v2/" {
		w.WriteHeader(200)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/tags/list") {
		tags := []string{}
		for tag := range fixture.tags {
			tags = append(tags, tag)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"name": "team/demo", "tags": tags})
		return
	}
	if strings.Contains(r.URL.Path, "/blobs/uploads/") {
		if r.Method == "POST" {
			if key := r.URL.Query().Get("mount"); key != "" {
				fixture.mounts++
				if fixture.mountStatus != 0 {
					w.WriteHeader(fixture.mountStatus)
					return
				}
				repository := strings.TrimPrefix(strings.Split(r.URL.Path, "/blobs/uploads/")[0], "/v2/")
				if _, exists := fixture.blobs[key]; exists && !fixture.disableMount && r.URL.Query().Get("from") == repository {
					w.Header().Set("Docker-Content-Digest", key)
					w.Header().Set("Location", "/v2/"+repository+"/blobs/"+key)
					w.WriteHeader(201)
					return
				}
			}
			w.Header().Set("Location", r.URL.Path+"upload")
			w.WriteHeader(202)
			return
		}
		key := r.URL.Query().Get("digest")
		if key != digest.FromBytes(body).String() {
			http.Error(w, "digest mismatch", 400)
			return
		}
		fixture.blobs[key] = body
		fixture.uploads++
		w.Header().Set("Docker-Content-Digest", key)
		w.Header().Set("Location", strings.Split(r.URL.Path, "/blobs/uploads/")[0]+"/blobs/"+key)
		w.WriteHeader(201)
		return
	}
	if _, key, ok := strings.Cut(r.URL.Path, "/blobs/"); ok {
		body, exists := fixture.blobs[key]
		if !exists {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Docker-Content-Digest", key)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if r.Method != "HEAD" {
			w.Write(body)
		}
		return
	}
	if _, key, ok := strings.Cut(r.URL.Path, "/manifests/"); ok {
		if r.Method == "PUT" {
			checksum := digest.FromBytes(body).String()
			fixture.manifests[checksum] = body
			if !strings.HasPrefix(key, "sha256:") {
				fixture.tags[key] = checksum
			}
			w.Header().Set("Docker-Content-Digest", checksum)
			w.WriteHeader(201)
			return
		}
		if value := fixture.tags[key]; value != "" {
			key = value
		}
		body, exists := fixture.manifests[key]
		if !exists {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Docker-Content-Digest", key)
		w.Header().Set("Content-Type", v1.MediaTypeImageManifest)
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if r.Method != "HEAD" {
			w.Write(body)
		}
		return
	}
	http.NotFound(w, r)
}
func packageWrite(t *testing.T, root, name, data string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}
func packageArchive(t *testing.T, root, name, kind, content string) {
	t.Helper()
	input := t.TempDir()
	packageWrite(t, input, "content.txt", content)
	for _, field := range attachmentFields {
		if field.kind != kind {
			continue
		}
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		if err := packAttachment(input, filename, field); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("unknown archive kind")
}

func exampleApp(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	packageWrite(t, directory, "manifest.yaml", `application:
  identifie: demo
  type: docker
  order: 0
platform:
  depends:
    - identifie: api
      type: in
    - identifie: admin
      type: in
    - identifie: external
      type: out
source:
  url: ./apps/demo/assets/main
  type: zip
future_field:
  preserved: true
`)
	packageWrite(t, directory, "apps/api/manifest.yaml", "application:\n  identifie: api\n  type: docker\n  order: 2\nweb:\n  url: ./assets/api\n  type: zip\n")
	packageWrite(t, directory, "apps/admin/manifest.yaml", "application:\n  identifie: admin\n  type: docker\n  order: 1\nweb:\n  url: ./assets/admin\n  type: zip\n")
	packageWrite(t, directory, "apps/demo/assets/main/content.txt", "main source")
	packageWrite(t, directory, "apps/api/assets/api/content.txt", "api frontend")
	packageWrite(t, directory, "apps/admin/assets/admin/content.txt", "admin frontend")
	packageWrite(t, directory, "README.md", "# Application\n")
	packageWrite(t, directory, "apps/demo/assets/extra.txt", "extra resource")
	packageWrite(t, directory, "assets/extra.txt", "root resource")
	packageWrite(t, directory, "docs/guide.txt", "application guide")
	return directory
}
func registrySession(t *testing.T, host string) clicommon.Session {
	t.Helper()
	password, err := clicommon.EncryptPassword("fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	return clicommon.Session{Host: host, Username: "fixture", Password: password}
}

func TestPushOciBlobMount(t *testing.T) {
	for _, tt := range []struct {
		name                       string
		exists, file, disableMount bool
		status, uploads            int
	}{
		{name: "existing blob skips opening local file", exists: true, file: true},
		{name: "missing blob uploads memory", uploads: 1},
		{name: "missing blob uploads file", file: true, uploads: 1},
		{name: "unsupported mount uploads file", exists: true, file: true, disableMount: true, uploads: 1},
		{name: "forbidden mount fails without upload", status: http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server, fixture := newAppRegistryFixture(t)
			content := []byte("attachment content")
			descriptor := v1.Descriptor{MediaType: "application/octet-stream", Digest: digest.FromBytes(content), Size: int64(len(content))}
			fixture.disableMount, fixture.mountStatus = tt.disableMount, tt.status
			fixture.blobs[v1.DescriptorEmptyJSON.Digest.String()] = []byte("{}")
			if tt.exists {
				fixture.blobs[descriptor.Digest.String()] = content
			}
			resource := commonlogic.FileOciDescriptor{Descriptor: descriptor, Content: content}
			if tt.file {
				resource.Content = nil
				resource.Path = filepath.Join(t.TempDir(), "attachment")
				if !tt.exists || tt.disableMount {
					if err := os.WriteFile(resource.Path, content, 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			repository, err := clicommon.NewRepository(clicommon.Target{Registry: strings.TrimPrefix(server.URL, "http://"), Repository: "team/demo", PlainHTTP: true}, clicommon.Session{})
			if err != nil {
				t.Fatal(err)
			}
			err = commonlogic.PushOciToRemote(context.Background(), repository, "1.0.0", []commonlogic.FileOciDescriptor{resource}, nil, nil)
			if (err != nil) != (tt.status != 0) {
				t.Fatalf("push error = %v, mount status = %d", err, tt.status)
			}
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if fixture.mounts != 1 || fixture.uploads != tt.uploads {
				t.Fatalf("mounts = %d, uploads = %d; want 1, %d", fixture.mounts, fixture.uploads, tt.uploads)
			}
			if tt.status == 0 && !bytes.Equal(fixture.blobs[descriptor.Digest.String()], content) {
				t.Fatal("uploaded blob content differs")
			}
			if tt.status != 0 && len(fixture.tags) != 0 {
				t.Fatal("failed upload published a tag")
			}
		})
	}
}

func TestAppPackagePushPullIncremental(t *testing.T) {
	server, fixture := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	session := registrySession(t, host)
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
	directory := exampleApp(t)
	ctx := context.Background()
	first, err := Push(ctx, target, session, directory, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	firstUploads := fixture.uploadCount()
	if first.Version != "1.0.0" || firstUploads == 0 {
		t.Fatalf("first result: %+v", first)
	}
	destination := filepath.Join(t.TempDir(), "pulled")
	pulled, err := Pull(ctx, target, clicommon.Session{}, destination)
	if err != nil {
		t.Fatal(err)
	}
	if pulled.Digest != first.Digest || pulled.Version != first.Version {
		t.Fatalf("pull result: %+v", pulled)
	}
	for name, expected := range map[string]string{
		"apps/demo/assets/main/content.txt":   "main source",
		"apps/api/assets/api/content.txt":     "api frontend",
		"apps/admin/assets/admin/content.txt": "admin frontend",
		"README.md":                           "# Application\n", "apps/demo/assets/extra.txt": "extra resource",
		"assets/extra.txt": "root resource", "docs/guide.txt": "application guide",
	} {
		after, err := os.ReadFile(filepath.Join(destination, name))
		if err != nil || string(after) != expected {
			t.Fatalf("round trip %s: %s, %v", name, after, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(destination, "manifest.yaml"))
	if !strings.Contains(string(raw), "preserved: true") {
		t.Fatalf("unknown manifest field lost: %s", raw)
	}
	// Repeating an explicit version reuses all content after converting from OCI.
	fixed := target
	fixed.Version = "1.0.0"
	repeated, err := Push(ctx, fixed, session, destination, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.uploadCount() != firstUploads {
		t.Fatalf("repeated content upload: %+v", repeated)
	}
	packageWrite(t, destination, "apps/admin/assets/admin/content.txt", "updated frontend")
	updated, err := Push(ctx, fixed, session, destination, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Digest == first.Digest || updated.Version != fixed.Version || fixture.uploadCount() != firstUploads+2 {
		t.Fatalf("same-tag update: %+v", updated)
	}
	second, err := Push(ctx, target, session, destination, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != "1.0.1" || fixture.uploadCount() != firstUploads+2 {
		t.Fatalf("incremental result: %+v", second)
	}
	packageWrite(t, destination, "apps/admin/assets/admin/content.txt", "another frontend")
	third, err := Push(ctx, target, session, destination, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.uploadCount() != firstUploads+4 {
		t.Fatalf("changed attachment plus files.json: %+v", third)
	}
	fixture.mu.Lock()
	latest := fixture.tags["latest"]
	fixture.mu.Unlock()
	if latest != "" {
		t.Fatal("push created a latest tag")
	}
	if _, err = Pull(ctx, target, clicommon.Session{}, destination); err == nil {
		t.Fatal("pull overwrote an existing directory")
	}
	// A separate local checkout selects the next version from remote version tags.
	independent, err := Push(ctx, target, session, directory, false, io.Discard)
	if err != nil || independent.Version != "1.0.3" {
		t.Fatalf("independent checkout push: %+v, %v", independent, err)
	}
	for _, root := range []string{directory, destination} {
		if _, err := os.Stat(filepath.Join(root, ".zpk-state.json")); !os.IsNotExist(err) {
			t.Fatal("push/pull still writes local synchronization state")
		}
	}
}

func TestAppPackageValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T, string)
	}{
		{"missing attachment", func(t *testing.T, root string) { os.RemoveAll(filepath.Join(root, "apps/demo/assets/main")) }},
		{"main references child assets", func(t *testing.T, root string) {
			packageWrite(t, root, "manifest.yaml", "application:\n  identifie: demo\n  type: docker\nweb:\n  url: ./apps/api/assets/api\nplatform:\n  depends:\n    - identifie: api\n      type: in\n    - identifie: admin\n      type: in\n")
		}},
		{"independent child backend", func(t *testing.T, root string) {
			packageWrite(t, root, "apps/api/manifest.yaml", "application:\n  identifie: api\n  type: docker\nsource:\n  url: ./assets/backend.zip\n  type: zip\n")
			packageWrite(t, root, "apps/api/assets/backend.zip", "independent source")
		}},
		{"missing child", func(t *testing.T, root string) { os.Remove(filepath.Join(root, "apps/api/manifest.yaml")) }},
		{"undeclared child", func(t *testing.T, root string) {
			packageWrite(t, root, "apps/other/manifest.yaml", "application:\n  identifie: other\n  type: docker\n")
		}},
		{"directory mismatch", func(t *testing.T, root string) {
			packageWrite(t, root, "apps/api/manifest.yaml", "application:\n  identifie: wrong\n  type: docker\n")
		}},
		{"escape reference", func(t *testing.T, root string) {
			packageWrite(t, root, "apps/api/manifest.yaml", "application:\n  identifie: api\n  type: docker\nsource:\n  url: ../secret.zip\n")
		}},
		{"symlink", func(t *testing.T, root string) {
			if err := os.Symlink("main", filepath.Join(root, "apps/demo/assets/link.zip")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := exampleApp(t)
			test.change(t, root)
			if _, err := pack(root, t.TempDir()); err == nil {
				t.Fatal("invalid package accepted")
			}
		})
	}
}

func TestAppMainAssetsRoundTrip(t *testing.T) {
	server, _ := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
	directory := exampleApp(t)
	data, err := os.ReadFile(filepath.Join(directory, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]interface{}
	if err = yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["web"] = map[string]interface{}{"type": "zip", "url": "./apps/demo/assets/frontend"}
	commonlogic.ManifestObject(raw, "platform")["helm"] = map[string]interface{}{"chartName": "./apps/demo/assets/chart"}
	data, err = yaml.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	packageWrite(t, directory, "manifest.yaml", string(data))
	packageWrite(t, directory, "apps/demo/assets/frontend/content.txt", "main frontend")
	packageWrite(t, directory, "apps/demo/assets/chart/content.txt", "main chart")
	identifier, err := ReadAppIdentifier(directory)
	if err != nil || identifier != "demo" {
		t.Fatalf("read main identifier: %q, %v", identifier, err)
	}
	if _, err = Push(context.Background(), target, registrySession(t, host), directory, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "main-assets")
	if _, err = Pull(context.Background(), target, clicommon.Session{}, destination); err != nil {
		t.Fatal(err)
	}
	for name, expected := range map[string]string{"main": "main source", "frontend": "main frontend", "chart": "main chart"} {
		filename := filepath.Join("apps", "demo", "assets", name, "content.txt")
		after, err := os.ReadFile(filepath.Join(destination, filename))
		if err != nil || string(after) != expected {
			t.Fatalf("main attachment %s: %q, %v", name, after, err)
		}
	}
	for _, name := range []string{"apps/demo/manifest.yaml"} {
		if _, err := os.Stat(filepath.Join(destination, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected path %s: %v", name, err)
		}
	}
	data, err = os.ReadFile(filepath.Join(destination, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct{ section, key, filename string }{
		{"source", "url", "main"},
		{"web", "url", "frontend"},
		{"platform.helm", "chartName", "chart"},
	} {
		if value := commonlogic.ManifestString(raw, field.section, field.key); value != "./apps/demo/assets/"+field.filename {
			t.Fatalf("main attachment reference: %s", value)
		}
	}
}

func TestAppPushAllowsVersionFormatsAndUpdates(t *testing.T) {
	for _, tag := range []string{"v1.2.3", "2026.11.18", "1.2.3"} {
		t.Run(tag, func(t *testing.T) {
			server, fixture := newAppRegistryFixture(t)
			host := strings.TrimPrefix(server.URL, "http://")
			target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true, Version: tag}
			session := registrySession(t, host)
			directory := exampleApp(t)
			first, err := Push(context.Background(), target, session, directory, false, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			firstUploads := fixture.uploadCount()
			packageWrite(t, directory, "apps/demo/assets/main/content.txt", "updated main source")
			updated, err := Push(context.Background(), target, session, directory, false, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if first.Digest == updated.Digest || updated.Version != tag || fixture.uploadCount() != firstUploads+2 {
				t.Fatalf("tag update: %+v", updated)
			}
			fixture.mu.Lock()
			current, latest := fixture.tags[tag], fixture.tags["latest"]
			fixture.mu.Unlock()
			if current != updated.Digest || latest != "" {
				t.Fatal("push must update only the requested version tag")
			}
		})
	}
}

func TestAppLatestFiltersNonVersionsAndIgnoresStaleAlias(t *testing.T) {
	server, fixture := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true, Version: "1.2.3"}
	session := registrySession(t, host)
	directory := exampleApp(t)
	first, err := Push(context.Background(), target, session, directory, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	target.Version = "v2.0.9"
	newest, err := Push(context.Background(), target, session, directory, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	fixture.mu.Lock()
	fixture.tags["latest"] = first.Digest
	fixture.tags["release"] = first.Digest
	fixture.tags["2026.11"] = first.Digest
	fixture.mu.Unlock()
	target.Version = "latest"
	pulled, err := Pull(context.Background(), target, clicommon.Session{}, filepath.Join(t.TempDir(), "latest"))
	if err != nil || pulled.Digest != newest.Digest || pulled.Version != "v2.0.9" {
		t.Fatalf("latest resolution: %+v, %v", pulled, err)
	}
	repository, err := clicommon.NewRepository(target, session)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := clicommon.ListVersions(context.Background(), repository)
	if err != nil || strings.Join(tags, ",") != "v2.0.9,1.2.3" {
		t.Fatalf("version filtering: %v, %v", tags, err)
	}
	target.Version = "latest"
	next, err := Push(context.Background(), target, session, directory, false, io.Discard)
	if err != nil || next.Version != "v2.0.10" {
		t.Fatalf("latest automatic push: %+v, %v", next, err)
	}
	fixture.mu.Lock()
	latest := fixture.tags["latest"]
	fixture.mu.Unlock()
	if latest != first.Digest {
		t.Fatal("push changed the existing latest tag")
	}
}

func TestAppPackagePreservesRemoteChildSource(t *testing.T) {
	directory := exampleApp(t)
	packageWrite(t, directory, "apps/api/manifest.yaml", "application:\n  identifie: api\n  type: docker\nsource:\n  url: https://source.example/api.zip\n  type: zip\n")
	pkg, err := pack(directory, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range pkg.Resources {
		if resource.Descriptor.MediaType != commonlogic.MediaTypeFilesJson {
			continue
		}
		var files map[string]string
		if err := json.Unmarshal(resource.Content, &files); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(files["api/manifest.yaml"], "https://source.example/api.zip") {
			t.Fatal("remote child source was rewritten")
		}
		return
	}
	t.Fatal("files.json layer missing")
}

func TestAppCredentialsStayWithSavedHost(t *testing.T) {
	session := registrySession(t, "default.test")
	credential, err := session.RegistryCredential("remote.test")
	if err != nil || credential.Username != "" || credential.Password != "" {
		t.Fatal("default credentials leaked to remote registry")
	}
}

func TestAppPackageUsesExistingOCIContract(t *testing.T) {
	pkg, err := pack(exampleApp(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	backendCount := 0
	for _, resource := range pkg.Resources {
		if resource.Descriptor.MediaType == commonlogic.MediaTypeFilesJson {
			if err := json.Unmarshal(resource.Content, &files); err != nil {
				t.Fatal(err)
			}
		}
		if strings.HasPrefix(resource.Descriptor.MediaType, commonlogic.MediaTypeBackendCodeZip) {
			backendCount++
			if resource.Descriptor.MediaType != commonlogic.MediaTypeBackendCodeZip {
				t.Fatal("backend layer introduced a nonstandard path suffix")
			}
		}
	}
	if len(files) != 3 || files["manifest.yaml"] == "" || files["api/manifest.yaml"] == "" || files["admin/manifest.yaml"] == "" || backendCount != 1 {
		t.Fatalf("runtime contract: files=%v, backends=%d", files, backendCount)
	}
}

func TestAppPackageExistingUnpackReadsOneBackendAndMultipleFrontends(t *testing.T) {
	server, _ := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
	session := registrySession(t, host)
	result, err := Push(context.Background(), target, session, exampleApp(t), false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := clicommon.NewRepository(target, session)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := commonlogic.GetOciManifest(context.Background(), repository, result.Version)
	if err != nil {
		t.Fatal(err)
	}
	backendCount := 0
	frontends := map[string]bool{}
	err = commonlogic.UnPackOciToLocal(context.Background(), repository, manifest, []string{commonlogic.MediaTypeBackendCodeZip, commonlogic.MediaTypeFrontedCodeZip}, func(mediaType, savePath string, reader io.Reader) error {
		data, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if mediaType == commonlogic.MediaTypeBackendCodeZip {
			backendCount++
			if savePath != "" || readArchiveContent(t, data) != "main source" {
				t.Fatalf("original backend contract: path=%q, data=%q", savePath, data)
			}
		} else {
			if !strings.HasPrefix(savePath, "Storage/") {
				t.Fatalf("original frontend path missing: %q", savePath)
			}
			frontends[readArchiveContent(t, data)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if backendCount != 1 || len(frontends) != 2 || !frontends["api frontend"] || !frontends["admin frontend"] {
		t.Fatalf("unpacked backends=%d, frontends=%v", backendCount, frontends)
	}
}

func TestAppPackageSharedContentAcrossChildren(t *testing.T) {
	server, _ := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
	directory := exampleApp(t)
	for _, name := range []string{"manifest.yaml", "apps/api/manifest.yaml"} {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]interface{}
		if err := yaml.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		reference := "./assets/shared"
		if name == "manifest.yaml" {
			reference = "./apps/demo/assets/shared"
		}
		raw["web"] = map[string]interface{}{"type": "zip", "url": reference}
		data, err = yaml.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		packageWrite(t, directory, name, string(data))
	}
	packageWrite(t, directory, "apps/demo/assets/shared/content.txt", "identical-content")
	packageWrite(t, directory, "apps/api/assets/shared/content.txt", "identical-content")
	if _, err := Push(context.Background(), target, registrySession(t, host), directory, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "pulled")
	if _, err := Pull(context.Background(), target, clicommon.Session{}, destination); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"apps/demo/assets/shared/content.txt", "apps/api/assets/shared/content.txt"} {
		data, err := os.ReadFile(filepath.Join(destination, name))
		if err != nil || string(data) != "identical-content" {
			t.Fatalf("shared file %s: %s, %v", name, data, err)
		}
	}
}

func TestAppPackageDeletionAndLatestResolution(t *testing.T) {
	server, _ := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true, Version: "2.0.0"}
	directory := exampleApp(t)
	first, err := Push(context.Background(), target, registrySession(t, host), directory, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(directory, "apps/demo/assets/extra.txt")); err != nil {
		t.Fatal(err)
	}
	target.Version = "1.0.0"
	if _, err := Push(context.Background(), target, registrySession(t, host), directory, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	latestTarget := target
	latestTarget.Version = "latest"
	latest, err := Pull(context.Background(), latestTarget, clicommon.Session{}, filepath.Join(t.TempDir(), "latest"))
	if err != nil || latest.Digest != first.Digest || latest.Version != "2.0.0" {
		t.Fatalf("latest resolution after uploading an older version: %+v, %v", latest, err)
	}
	destination := filepath.Join(t.TempDir(), "older")
	if _, err := Pull(context.Background(), target, clicommon.Session{}, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, "apps/demo/assets/extra.txt")); !os.IsNotExist(err) {
		t.Fatal("new snapshot inherited a deleted resource")
	}
	target.Version = "2.0.0"
	destination = filepath.Join(t.TempDir(), "newer")
	if _, err := Pull(context.Background(), target, clicommon.Session{}, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, "apps/demo/assets/extra.txt")); err != nil {
		t.Fatal("historical snapshot was changed")
	}
}

func TestAppPackageRejectsUnsafePathsAndCorruptContent(t *testing.T) {
	for _, kind := range []string{"path", "digest"} {
		t.Run(kind, func(t *testing.T) {
			server, fixture := newAppRegistryFixture(t)
			host := strings.TrimPrefix(server.URL, "http://")
			target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
			if _, err := Push(context.Background(), target, registrySession(t, host), exampleApp(t), false, io.Discard); err != nil {
				t.Fatal(err)
			}
			fixture.mu.Lock()
			original := fixture.tags["1.0.0"]
			var manifest v1.Manifest
			if err := json.Unmarshal(fixture.manifests[original], &manifest); err != nil {
				fixture.mu.Unlock()
				t.Fatal(err)
			}
			for index := range manifest.Layers {
				layer := &manifest.Layers[index]
				if layer.Annotations[v1.AnnotationTitle] != "README.md" {
					continue
				}
				if kind == "path" {
					layer.Annotations[v1.AnnotationTitle] = "../outside.md"
				} else {
					fixture.blobs[layer.Digest.String()] = []byte("corrupted-content")
				}
			}
			data, err := json.Marshal(manifest)
			if err != nil {
				fixture.mu.Unlock()
				t.Fatal(err)
			}
			checksum := digest.FromBytes(data).String()
			fixture.manifests[checksum], fixture.tags["unsafe"] = data, checksum
			fixture.mu.Unlock()
			target.Version = "unsafe"
			destination := filepath.Join(t.TempDir(), "output")
			if _, err := Pull(context.Background(), target, clicommon.Session{}, destination); err == nil {
				t.Fatal("unsafe/corrupt package was accepted")
			}
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatal("failed pull exposed a partial directory")
			}
		})
	}
}

func TestAppPullUsesDefaultDirectoriesWithoutPathAnnotations(t *testing.T) {
	server, fixture := newAppRegistryFixture(t)
	host := strings.TrimPrefix(server.URL, "http://")
	target := clicommon.Target{Registry: host, Repository: "team/demo", Identifie: "demo", PlainHTTP: true}
	first, err := Push(context.Background(), target, registrySession(t, host), exampleApp(t), false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	fixture.mu.Lock()
	var manifest v1.Manifest
	if err := json.Unmarshal(fixture.manifests[first.Digest], &manifest); err != nil {
		fixture.mu.Unlock()
		t.Fatal(err)
	}
	manifest.Annotations = nil
	for index := range manifest.Layers {
		manifest.Layers[index].Annotations = nil
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		fixture.mu.Unlock()
		t.Fatal(err)
	}
	checksum := digest.FromBytes(data).String()
	fixture.manifests[checksum], fixture.tags["1.0.0"] = data, checksum
	delete(fixture.tags, "latest")
	fixture.mu.Unlock()
	destination := filepath.Join(t.TempDir(), "default-directories")
	result, err := Pull(context.Background(), target, clicommon.Session{}, destination)
	if err != nil {
		t.Fatal(err)
	}
	if result.Version != "1.0.0" {
		t.Fatalf("default latest resolution: %+v", result)
	}
	for _, filename := range []string{"manifest.yaml", "apps/demo/assets/backend/content.txt", "apps/api/assets/frontend/content.txt", "apps/admin/assets/frontend/content.txt"} {
		if _, err := os.Stat(filepath.Join(destination, filename)); err != nil {
			t.Fatalf("default file %s: %v", filename, err)
		}
	}
}
