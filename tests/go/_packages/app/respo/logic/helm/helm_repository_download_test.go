package helm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRepositoryDownloadResolvesVersionAndRelativeChartURL(t *testing.T) {
	for _, name := range []string{"HELM_CACHE_HOME", "HELM_CONFIG_HOME", "HELM_DATA_HOME"} {
		t.Setenv(name, t.TempDir())
	}
	archive := contractArchive(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repo/index.yaml":
			fmt.Fprint(w, "apiVersion: v1\nentries:\n  contract-app:\n    - apiVersion: v2\n      name: contract-app\n      version: 1.2.3\n      urls: [packages/chart.tgz]\n")
		case "/repo/packages/chart.tgz":
			http.ServeFile(w, r, archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	got, err := (HelmRepository{}).DownloadChart(server.URL+"/repo", "contract-app", "1.2.3", dir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(got) != dir {
		t.Fatalf("download escaped output directory: %q", got)
	}
	if stat, err := os.Stat(got); err != nil || stat.Size() == 0 {
		t.Fatalf("download missing/empty: %v", err)
	}
	if len(contractObjectsOfKind(renderContractChart(t, got, nil), "Deployment")) != 1 {
		t.Fatal("downloaded chart is not renderable")
	}
	for _, tt := range []struct{ repo, chart, version string }{
		{server.URL + "/repo", "missing", "1.2.3"}, {server.URL + "/repo", "contract-app", "9.9.9"}, {server.URL + "/missing", "contract-app", "1.2.3"},
	} {
		if path, err := (HelmRepository{}).DownloadChart(tt.repo, tt.chart, tt.version, t.TempDir()); err == nil || path != "" {
			t.Fatalf("invalid download = %q, %v", path, err)
		}
	}
}
