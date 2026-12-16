package function

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadFileDoesNotForceRangeWhenServerDoesNotAdvertiseResume(t *testing.T) {
	body := []byte("complete file content")
	var rangeHeader string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "21")
		switch r.Method {
		case http.MethodHead:
			return
		case http.MethodGet:
			rangeHeader = r.Header.Get("Range")
			_, _ = w.Write(body)
		default:
			t.Fatalf("unexpected method: %s", r.Method)
		}
	}))
	defer server.Close()

	dst := filepath.Join(t.TempDir(), "download.zip")
	if err := os.WriteFile(dst, []byte("partial"), 0o666); err != nil {
		t.Fatal(err)
	}

	if err := DownloadFile(context.Background(), server.URL, dst); err != nil {
		t.Fatal(err)
	}

	if rangeHeader != "" {
		t.Fatalf("unexpected Range header: %q", rangeHeader)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("downloaded content mismatch: %q", got)
	}
}
