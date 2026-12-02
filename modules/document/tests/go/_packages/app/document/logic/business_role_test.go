package logic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/w7panel/w7panel-zpk/modules/document/common/entity"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/app"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/permission"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/zpk"
)

func TestLibraryBusinessAdministratorBypass(t *testing.T) {
	previous := service.PermissionSdk
	t.Cleanup(func() { service.PermissionSdk = previous })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/zpk/v2/openapi/resource/check" {
			t.Errorf("unexpected route: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]bool{"allowed": false}})
	}))
	defer server.Close()
	service.PermissionSdk = permission.New(server.URL, app.New("test-app", "test-secret"))
	library := entity.DocumentLibrary{Namespace: "app_doc", Identifie: "demo", UserID: 42}
	for _, check := range []func(zpk.User) (bool, error){
		func(user zpk.User) (bool, error) { return (Library{}).CanRead(t.Context(), user, library) },
		func(user zpk.User) (bool, error) { return (Library{}).CanManage(t.Context(), user, library) },
	} {
		before := calls.Load()
		allowed, err := check(zpk.User{ID: 77, Admin: true})
		if err != nil || !allowed || calls.Load() != before {
			t.Fatalf("administrator was not handled in business: %v %v", allowed, err)
		}
		allowed, err = check(zpk.User{ID: 77, Role: "user"})
		if err != nil || allowed || calls.Load() != before+1 {
			t.Fatalf("ordinary user bypassed resource check: %v %v", allowed, err)
		}
	}
}
