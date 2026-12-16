package client

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/service/registry/types"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestManifestExistReturnsFalseForNotFound(t *testing.T) {
	c := &client{
		url: "http://registry.example",
		client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("not found")),
			}, nil
		})},
	}

	exists, descriptor, err := c.ManifestExist("demo", "latest")
	if err != nil {
		t.Fatalf("ManifestExist: %v", err)
	}
	if exists || descriptor != nil {
		t.Fatalf("unexpected result: exists=%v descriptor=%v", exists, descriptor)
	}
}

func TestRegistryErrorPreservesCodeAndStatus(t *testing.T) {
	err := (&types.Error{Code: types.ForbiddenCode, StatusCode: http.StatusForbidden, Body: "denied"})
	if !types.IsCode(err, types.ForbiddenCode) {
		t.Fatal("typed registry error code was not recognized")
	}
	if types.IsCode(err, types.NotFoundCode) {
		t.Fatal("registry error matched the wrong code")
	}
}
