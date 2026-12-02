package respo

import (
	"context"
	"fmt"
	clicommon "github.com/w7panel/w7panel-zpk/cli/app/application/logic/common"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestPushLegacyNamespace(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		repository  string
		legacyEmpty bool
		want        string
		wantError   bool
	}{
		{"app authentication denied", 401, "app/demo", false, "zpk_oci/demo", false},
		{"app missing", 404, "app/demo", false, "zpk_oci/demo", false},
		{"app empty", 204, "app/demo", false, "zpk_oci/demo", false},
		{"prefer app", 200, "app/demo", false, "app/demo", false},
		{"new application", 204, "app/demo", true, "app/demo", false},
		{"old server new application", 401, "app/demo", true, "zpk_oci/demo", false},
		{"do not fallback on server error", 500, "app/demo", false, "", true},
		{"keep custom namespace", 200, "team/demo", false, "team/demo", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seed, fixture := newAppRegistryFixture(t)
			directory := exampleApp(t)
			seedTarget := clicommon.Target{Registry: strings.TrimPrefix(seed.URL, "http://"), Repository: "zpk_oci/demo", Identifie: "demo", PlainHTTP: true, Version: "1.0.0"}
			if _, err := Push(context.Background(), seedTarget, clicommon.Session{}, directory, false, nil); err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var writes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/tags/list") {
					if strings.HasPrefix(r.URL.Path, "/v2/"+tc.repository+"/") && tc.status != 200 {
						if tc.status == 204 {
							w.Header().Set("Content-Type", "application/json")
							fmt.Fprint(w, `{"tags":[]}`)
						} else {
							w.WriteHeader(tc.status)
						}
						return
					}
					if tc.legacyEmpty && strings.HasPrefix(r.URL.Path, "/v2/zpk_oci/") {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `{"tags":[]}`)
						return
					}
				}
				if r.Method == "PUT" && strings.Contains(r.URL.Path, "/manifests/") {
					mu.Lock()
					writes = append(writes, r.URL.Path)
					mu.Unlock()
				}
				fixture.ServeHTTP(w, r)
			}))
			defer server.Close()
			target := clicommon.Target{Registry: strings.TrimPrefix(server.URL, "http://"), Repository: tc.repository, Identifie: "demo", PlainHTTP: true}
			result, err := Push(context.Background(), target, clicommon.Session{}, directory, false, nil)
			if (err != nil) != tc.wantError {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if tc.wantError {
				if len(writes) > 0 {
					t.Fatal("unexpected manifest writes")
				}
				return
			}
			if result.Reference != target.Registry+"/"+tc.want {
				t.Fatalf("unexpected reference %s", result.Reference)
			}
			version := "1.0.1"
			if tc.legacyEmpty {
				version = "1.0.0"
			}
			if result.Version != version {
				t.Fatalf("version=%s want=%s", result.Version, version)
			}
			if len(writes) == 0 {
				t.Fatal("missing manifest writes")
			}
			for _, p := range writes {
				if !strings.HasPrefix(p, "/v2/"+tc.want+"/manifests/") {
					t.Fatalf("wrong write path %s", p)
				}
			}
		})
	}
}
