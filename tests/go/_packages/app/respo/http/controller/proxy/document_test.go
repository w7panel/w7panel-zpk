package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDocumentProxy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/doc/file/save?mode=edit" {
			t.Errorf("path changed: %s", r.URL.RequestURI())
		}
		if r.Header.Get("X-Document-Token") != "document-test-token" {
			t.Error("missing document credential")
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"ref":"app_doc/demo"}` {
			t.Errorf("body changed: %s", body)
		}
		w.Header().Set("X-Document-Token", "refreshed-test-token")
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":"conflict"}`))
	}))
	defer upstream.Close()
	engine := gin.New()
	engine.Any("/doc/*path", NewDocument(upstream.URL))
	request := httptest.NewRequest("POST", "/doc/file/save?mode=edit", strings.NewReader(`{"ref":"app_doc/demo"}`))
	request.Header.Set("X-Document-Token", "document-test-token")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request.WithContext(ctx))
	if response.Code != 409 || response.Body.String() != `{"error":"conflict"}` || response.Header().Get("X-Document-Token") != "refreshed-test-token" {
		t.Fatalf("response changed: %+v", response)
	}
}

func TestDocumentProxyDownloadAndOpenAPI(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="documents.zip"`)
		_, _ = w.Write([]byte("zip-content"))
	}))
	defer upstream.Close()
	engine := gin.New()
	engine.Any("/doc/*path", NewDocument(upstream.URL))
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest("GET", "/doc/download?ref=app_doc%2Fdemo", nil).WithContext(ctx))
	if response.Code != 200 || response.Body.String() != "zip-content" || response.Header().Get("Content-Type") != "application/zip" || response.Header().Get("Content-Disposition") == "" {
		t.Fatalf("download changed: %+v", response)
	}
	for _, path := range []string{"/doc/openapi", "/doc/openapi/file/save"} {
		response = httptest.NewRecorder()
		engine.ServeHTTP(response, httptest.NewRequest("POST", path, nil))
		if response.Code != 404 {
			t.Fatalf("openapi exposed: %s %d", path, response.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("openapi reached upstream: %d calls", calls)
	}
}

func TestDocumentProxyInvalidTarget(t *testing.T) {
	for _, target := range []string{"", "file:///tmp/doc", "http://example.test/path", "http://user:password@example.test"} {
		engine := gin.New()
		engine.Any("/doc/*path", NewDocument(target))
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, httptest.NewRequest("POST", "/doc/login", nil))
		if response.Code != 503 {
			t.Fatalf("target %q: %d", target, response.Code)
		}
	}
}
