package registry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckPull(t *testing.T) {
	const valid = `Bearer realm="http://auth.example.com/custom/token",service="actual-registry",scope="repository:app/demo:pull"`
	for _, tc := range []struct {
		name   string
		status int
		header string
		want   bool
	}{
		{"actual config", 401, valid, true},
		{"no challenge", 401, "", false},
		{"other repository", 401, `Bearer realm="https://auth.example.com/token",service="actual",scope="repository:app/other:pull"`, false},
		{"push", 401, `Bearer realm="https://auth.example.com/token",service="actual",scope="repository:app/demo:push"`, false},
		{"invalid realm", 401, `Bearer realm="javascript:bad",service="actual",scope="repository:app/demo:pull"`, false},
		{"redirect", 302, valid, false},
		{"server error", 500, valid, false},
		{"anonymous success", 200, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/proxy/v2/app/demo/tags/list" {
					t.Errorf("unexpected probe: %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "" {
					t.Error("probe must be anonymous")
				}
				w.Header().Set("WWW-Authenticate", tc.header)
				if tc.status == 302 {
					w.Header().Set("Location", "http://unexpected.invalid/")
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			allowed, got, err := CheckPull(t.Context(), server.URL+"/proxy/", "app/demo", "")
			if allowed != (tc.status == 200) {
				t.Fatalf("unexpected allowed=%v", allowed)
			}
			if (err == nil) != tc.want {
				t.Fatalf("challenge=%q err=%v", got, err)
			}
			if tc.want && tc.status == 401 && got != valid {
				t.Fatalf("rewritten challenge: %q", got)
			}
		})
	}
}

func TestCheckPullCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := CheckPull(ctx, "http://registry.example.com", "app/demo", ""); err == nil {
		t.Fatal("cancellation ignored")
	}
	for _, endpoint := range []string{"", "registry.example.com", "ftp://registry.example.com", "https://user:password@registry.example.com"} {
		if _, _, err := CheckPull(t.Context(), endpoint, "app/demo", ""); err == nil {
			t.Fatal(fmt.Sprint("invalid endpoint accepted: ", endpoint))
		}
	}
}
