package respo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	clicommon "github.com/w7panel/w7panel-zpk/cli/app/application/logic/common"
)

func TestPullLegacyNamespace(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		repository string
		version    string
		fallback   bool
		wantError  bool
	}{
		{"auth endpoint rejects app", 401, "app/demo", "", true, false},
		{"forbidden", 403, "app/demo", "1.0.0", true, false},
		{"missing explicit version", 404, "app/demo", "1.0.0", true, false},
		{"missing tags", 404, "app/demo", "", true, false},
		{"empty tags", 204, "app/demo", "", true, false},
		{"prefer current namespace", 200, "app/demo", "", false, false},
		{"server failure", 500, "app/demo", "1.0.0", false, true},
		{"explicit other namespace", 404, "team/demo", "1.0.0", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seed, fixture := newAppRegistryFixture(t)
			seedTarget := clicommon.Target{Registry: strings.TrimPrefix(seed.URL, "http://"), Repository: "zpk_oci/demo", Identifie: "demo", PlainHTTP: true, Version: "1.0.0"}
			if _, err := Push(context.Background(), seedTarget, clicommon.Session{}, exampleApp(t), false, nil); err != nil {
				t.Fatal(err)
			}
			var legacyCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/v2/zpk_oci/") {
					legacyCalls.Add(1)
					fixture.ServeHTTP(w, r)
					return
				}
				if r.URL.Path == "/auth" {
					w.WriteHeader(401)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/v2/"+tc.repository+"/") {
					if tc.status == 401 {
						w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="http://%s/auth",service="docker-registry",scope="repository:%s:pull"`, r.Host, tc.repository))
						w.WriteHeader(401)
						return
					}
					if tc.status == 204 {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `{"tags":[]}`)
						return
					}
					if tc.status != 200 {
						w.WriteHeader(tc.status)
						return
					}
				}
				fixture.ServeHTTP(w, r)
			}))
			defer server.Close()
			target := clicommon.Target{Registry: strings.TrimPrefix(server.URL, "http://"), Repository: tc.repository, Identifie: "demo", PlainHTTP: true, Version: tc.version}
			destination := filepath.Join(t.TempDir(), "download")
			result, err := Pull(context.Background(), target, clicommon.Session{}, destination)
			if (err != nil) != tc.wantError {
				t.Fatalf("result=%v error=%v", result, err)
			}
			if got := legacyCalls.Load() > 0; got != tc.fallback {
				t.Fatalf("legacy requested=%v want=%v", got, tc.fallback)
			}
			if err == nil {
				expected := target.Reference()
				if tc.fallback {
					expected = target.Registry + "/zpk_oci/demo"
				}
				if result.Reference != expected || result.Version != "1.0.0" {
					t.Fatalf("unexpected result: %+v", result)
				}
				if _, err := os.Stat(filepath.Join(destination, "manifest.yaml")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestPullReportsBothNamespaceErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer server.Close()
	target := clicommon.Target{Registry: strings.TrimPrefix(server.URL, "http://"), Repository: "app/demo", Identifie: "demo", Version: "1.0.0", PlainHTTP: true}
	_, err := Pull(context.Background(), target, clicommon.Session{}, filepath.Join(t.TempDir(), "download"))
	if err == nil || !strings.Contains(err.Error(), "app 路径") || !strings.Contains(err.Error(), "zpk_oci 路径") {
		t.Fatalf("missing namespace errors: %v", err)
	}
}
