package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/content/memory"
)

func TestMigrationRetryUnlimitedAndLogging(t *testing.T) {
	attempts, notifications := 0, 0
	err := migrationRetry(context.Background(), 2, 0, func(ctx context.Context) error {
		if _, limited := ctx.Deadline(); limited {
			t.Fatal("unexpected deadline for unlimited attempt")
		}
		attempts++
		if attempts == 1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}, func(attempt int, err error) {
		notifications++
		if attempt != 1 || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal("incorrect retry information")
		}
	})
	if err != nil || attempts != 2 || notifications != 1 {
		t.Fatalf("err=%v attempts=%d notifications=%d", err, attempts, notifications)
	}
}

// Synthetic layers exercise the real copy graph without allocating their full
// content. A reader rejects large read buffers to catch whole-layer buffering.
type migrationZeroReader struct{}

func (migrationZeroReader) Read(p []byte) (int, error) {
	if len(p) > 128*1024 {
		return 0, errors.New("layer read buffer exceeds streaming bound")
	}
	clear(p)
	return len(p), nil
}

type migrationStreamingSource struct {
	*memory.Store
	layer v1.Descriptor
}

func (s migrationStreamingSource) Fetch(ctx context.Context, d v1.Descriptor) (io.ReadCloser, error) {
	if d.Digest == s.layer.Digest {
		return io.NopCloser(io.LimitReader(migrationZeroReader{}, d.Size)), nil
	}
	return s.Store.Fetch(ctx, d)
}

type migrationStreamingDestination struct {
	*memory.Store
	layer  v1.Descriptor
	stored atomic.Bool
}

func (s *migrationStreamingDestination) Exists(ctx context.Context, d v1.Descriptor) (bool, error) {
	if d.Digest == s.layer.Digest {
		return s.stored.Load(), nil
	}
	return s.Store.Exists(ctx, d)
}
func (s *migrationStreamingDestination) Push(ctx context.Context, d v1.Descriptor, r io.Reader) error {
	if d.Digest != s.layer.Digest {
		return s.Store.Push(ctx, d, r)
	}
	digester := digest.Canonical.Digester()
	n, err := io.CopyBuffer(digester.Hash(), r, make([]byte, 32*1024))
	if err != nil {
		return err
	}
	if n != d.Size || digester.Digest() != d.Digest {
		return errors.New("streamed layer integrity mismatch")
	}
	s.stored.Store(true)
	return nil
}

func TestMigrationLargeLayerStreams(t *testing.T) {
	ctx := context.Background()
	src := migrationStreamingSource{Store: memory.New()}
	const size = 64 * 1024 * 1024
	digester := digest.Canonical.Digester()
	if _, err := io.CopyBuffer(digester.Hash(), io.LimitReader(migrationZeroReader{}, size), make([]byte, 32*1024)); err != nil {
		t.Fatal(err)
	}
	src.layer = v1.Descriptor{MediaType: v1.MediaTypeImageLayer, Digest: digester.Digest(), Size: size}
	configData := []byte("{}")
	config := v1.Descriptor{MediaType: v1.MediaTypeImageConfig, Digest: digest.FromBytes(configData), Size: 2}
	if err := src.Push(ctx, config, bytes.NewReader(configData)); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageManifest, Config: config, Layers: []v1.Descriptor{src.layer}})
	if err != nil {
		t.Fatal(err)
	}
	root := v1.Descriptor{MediaType: v1.MediaTypeImageManifest, Digest: digest.FromBytes(data), Size: int64(len(data))}
	if err := src.Push(ctx, root, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if err := src.Tag(ctx, root, root.Digest.String()); err != nil {
		t.Fatal(err)
	}
	dst := &migrationStreamingDestination{Store: memory.New(), layer: src.layer}
	if err := copyMigrationTag(ctx, src, dst, root.Digest.String(), "large", 3); err != nil {
		t.Fatal(err)
	}
	if !dst.stored.Load() {
		t.Fatal("layer was not streamed")
	}
}

func TestMigrationWorkersBoundedAndFailureContinues(t *testing.T) {
	var active, peak atomic.Int32
	gate := make(chan struct{})
	var release sync.Once
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/_catalog":
			_, _ = w.Write([]byte(`{"repositories":["team/demo"]}`))
		case "/v2/team/demo/tags/list":
			_, _ = w.Write([]byte(`{"tags":["v1","v2","v3","v4"]}`))
		default:
			n := active.Add(1)
			defer active.Add(-1)
			for old := peak.Load(); n > old; old = peak.Load() {
				if peak.CompareAndSwap(old, n) {
					break
				}
			}
			if n == 2 {
				release.Do(func() { close(gate) })
			}
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
			if strings.HasSuffix(r.URL.Path, "/v3") {
				http.Error(w, "unavailable", 503)
				return
			}
			w.Header().Set("Content-Type", v1.MediaTypeImageManifest)
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()
	var report, progress bytes.Buffer
	err := MigrateRegistry(ctx, MigrationOptions{
		Source:      MigrationEndpoint{Address: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true},
		Destination: MigrationEndpoint{Address: "unreachable.invalid"}, DryRun: true,
		Attempts: 1, Concurrency: 3, Workers: 2, ItemTimeout: time.Second,
		Report: &report, Progress: &progress,
	})
	if err == nil || ctx.Err() != nil {
		t.Fatalf("expected item failure, got %v", err)
	}
	if peak.Load() != 2 {
		t.Fatalf("peak concurrency=%d, want 2", peak.Load())
	}
	decoder := json.NewDecoder(&report)
	planned, failed := 0, 0
	for decoder.More() {
		var record migrationRecord
		if err := decoder.Decode(&record); err != nil {
			t.Fatal(err)
		}
		switch record.Status {
		case "planned":
			planned++
		case "failed":
			failed++
		}
	}
	if planned != 3 || failed != 1 {
		t.Fatalf("planned=%d failed=%d", planned, failed)
	}
	if !strings.Contains(progress.String(), "失败原因 team/demo:v3") || !strings.Contains(progress.String(), "503") {
		t.Fatalf("missing actionable transfer error: %s", progress.String())
	}
}

func TestMigrationWorkersCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/_catalog":
			_, _ = w.Write([]byte(`{"repositories":["team/demo"]}`))
		case "/v2/team/demo/tags/list":
			_, _ = w.Write([]byte(`{"tags":["v1","v2","v3"]}`))
		default:
			once.Do(func() { close(started) })
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	done := make(chan error, 1)
	go func() {
		var report bytes.Buffer
		done <- MigrateRegistry(ctx, MigrationOptions{
			Source:      MigrationEndpoint{Address: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true},
			Destination: MigrationEndpoint{Address: "unreachable.invalid"}, DryRun: true,
			Attempts: 3, Concurrency: 3, Workers: 2, ItemTimeout: time.Minute, Report: &report,
		})
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled migration succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not stop")
	}
}

func TestMigrationPaginationDryRun(t *testing.T) {
	var report bytes.Buffer
	seen := map[string]bool{}
	var seenMu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMu.Lock()
		seen[r.URL.RequestURI()] = true
		seenMu.Unlock()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			t.Errorf("unexpected write %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/_catalog":
			if r.URL.Query().Get("last") == "public/demo" {
				_, _ = w.Write([]byte(`{"repositories":["zpk_oci/demo"]}`))
			} else {
				w.Header().Set("Link", `</v2/_catalog?last=public/demo>; rel="next"`)
				_, _ = w.Write([]byte(`{"repositories":["public/demo"]}`))
			}
		case "/v2/public/demo/tags/list", "/v2/zpk_oci/demo/tags/list":
			if r.URL.Query().Get("last") == "v1" {
				_, _ = w.Write([]byte(`{"tags":["v2"]}`))
			} else {
				w.Header().Set("Link", `<`+r.URL.Path+`?last=v1>; rel="next"`)
				_, _ = w.Write([]byte(`{"tags":["v1"]}`))
			}
		default:
			w.Header().Set("Content-Type", v1.MediaTypeImageManifest)
			w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()
	err := MigrateRegistry(context.Background(), MigrationOptions{
		Source:      MigrationEndpoint{Address: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true},
		Destination: MigrationEndpoint{Address: "unreachable.invalid"}, DryRun: true,
		Attempts: 1, Concurrency: 3, ItemTimeout: time.Second, Report: &report,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(report.String()), "\n"); len(lines) != 4 {
		t.Fatalf("report: %s", report.String())
	}
	if !seen["/v2/_catalog?last=public/demo"] || !seen["/v2/zpk_oci/demo/tags/list?last=v1"] {
		t.Fatalf("pagination not followed: %v", seen)
	}
}

func TestMigrationRecordsFailureAndContinues(t *testing.T) {
	var report bytes.Buffer
	visited := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/_catalog":
			_, _ = w.Write([]byte(`{"repositories":["a/broken","z/empty"]}`))
		case "/v2/a/broken/tags/list":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "/v2/z/empty/tags/list":
			visited = true
			_, _ = w.Write([]byte(`{"tags":[]}`))
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	}))
	defer srv.Close()
	err := MigrateRegistry(context.Background(), MigrationOptions{
		Source:      MigrationEndpoint{Address: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true},
		Destination: MigrationEndpoint{Address: "unreachable.invalid"}, DryRun: true,
		Attempts: 1, Concurrency: 3, ItemTimeout: time.Second, Report: &report,
	})
	if err == nil || !visited || !strings.Contains(report.String(), `"status":"failed"`) {
		t.Fatalf("err=%v continued=%v report=%s", err, visited, report.String())
	}
}

func TestMigrationCopiesAllPlatformsAndReferrers(t *testing.T) {
	for _, format := range []string{"oci", "docker"} {
		t.Run(format, func(t *testing.T) {
			ctx := context.Background()
			src, dst := memory.New(), memory.New()
			var nodes []v1.Descriptor
			push := func(media string, data []byte) v1.Descriptor {
				d := v1.Descriptor{MediaType: media, Digest: digest.FromBytes(data), Size: int64(len(data))}
				if err := src.Push(ctx, d, bytes.NewReader(data)); err != nil {
					t.Fatal(err)
				}
				nodes = append(nodes, d)
				return d
			}
			marshal := func(value any) []byte {
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			manifestMedia, indexMedia := v1.MediaTypeImageManifest, v1.MediaTypeImageIndex
			if format == "docker" {
				manifestMedia = "application/vnd.docker.distribution.manifest.v2+json"
				indexMedia = "application/vnd.docker.distribution.manifest.list.v2+json"
			}
			var manifests []v1.Descriptor
			for _, arch := range []string{"amd64", "arm64", "arm"} {
				config := push(v1.MediaTypeImageConfig, marshal(map[string]string{"architecture": arch, "os": "linux"}))
				layer := push(v1.MediaTypeImageLayer, []byte("layer-"+arch))
				d := push(manifestMedia, marshal(v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: manifestMedia, Config: config, Layers: []v1.Descriptor{layer}}))
				d.Platform = &v1.Platform{OS: "linux", Architecture: arch}
				if arch == "arm" {
					d.Platform.Variant = "v7"
				}
				manifests = append(manifests, d)
			}
			root := push(indexMedia, marshal(v1.Index{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: indexMedia, Manifests: manifests}))
			if err := src.Tag(ctx, root, root.Digest.String()); err != nil {
				t.Fatal(err)
			}
			// An untagged signature associated with the index must also migrate.
			config := push(v1.MediaTypeEmptyJSON, []byte("{}"))
			push(v1.MediaTypeImageManifest, marshal(v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageManifest, ArtifactType: "application/test.signature", Config: config, Subject: &root, Layers: []v1.Descriptor{}}))
			for i := 0; i < 2; i++ { // rerunning against an existing destination remains valid
				if err := copyMigrationTag(ctx, src, dst, root.Digest.String(), "latest", 3); err != nil {
					t.Fatal(err)
				}
			}
			for _, node := range nodes {
				if exists, err := dst.Exists(ctx, node); err != nil || !exists {
					t.Fatalf("missing %s (%s): %v", node.Digest, node.MediaType, err)
				}
			}
			actual, err := dst.Resolve(ctx, "latest")
			if err != nil || actual.Digest != root.Digest {
				t.Fatalf("index changed: %v", err)
			}
		})
	}
}

func TestMigrationCopiesCustomOCILayers(t *testing.T) {
	ctx := context.Background()
	src, dst := memory.New(), memory.New()
	push := func(media string, data []byte) v1.Descriptor {
		d := v1.Descriptor{MediaType: media, Digest: digest.FromBytes(data), Size: int64(len(data))}
		if err := src.Push(ctx, d, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		return d
	}
	config := push("application/vnd.test.zpk.config", []byte("{}"))
	layer := push("application/vnd.test.zpk.source", []byte("source archive"))
	data, err := json.Marshal(v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageManifest, Config: config, Layers: []v1.Descriptor{layer}})
	if err != nil {
		t.Fatal(err)
	}
	root := push(v1.MediaTypeImageManifest, data)
	if err := src.Tag(ctx, root, root.Digest.String()); err != nil {
		t.Fatal(err)
	}
	if err := copyMigrationTag(ctx, src, dst, root.Digest.String(), "v1", 3); err != nil {
		t.Fatal(err)
	}
	if ok, err := dst.Exists(ctx, layer); err != nil || !ok {
		t.Fatalf("custom layer missing: %v", err)
	}
}
