package logic

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/opencontainers/go-digest"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestRepositoryPushMigratedVersionDoesNotSync(t *testing.T) {
	previousConfig := facade.Config
	facade.Config = viper.New()
	t.Cleanup(func() { facade.Config = previousConfig })
	raw := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","annotations":{"w7.cc/migrated-from":"zpk_oci/demo"}}`)
	manifestDigest := digest.FromBytes(raw)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Docker-Content-Digest", manifestDigest.String())
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(raw)
		}
	}))
	defer server.Close()
	facade.Config.Set("registry_cli.default.url", server.URL)
	facade.Config.Set("setting.depot.oci_namespace", "app")
	// No Depot or database is registered: migration callbacks must stop before
	// loading versions, clearing local files or enqueuing publication.
	FormulaPublish{}.OnRepositoryPushed(registry.RegistryRepositoryWebHookPayLoad{
		Event: registry.Event{Target: registry.Target{Repository: "app/demo", Tag: "1.0", Digest: manifestDigest.String()}},
	})
}
