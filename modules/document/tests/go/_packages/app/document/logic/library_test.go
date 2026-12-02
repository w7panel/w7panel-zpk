package logic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/modules/document/common/dao"
	"github.com/w7panel/w7panel-zpk/modules/document/common/entity"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/app"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/permission"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/zpk"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLibraryNamespacesWithoutCategories(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "document.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&entity.DocumentLibrary{}, &entity.DocumentFile{}); err != nil {
		t.Fatal(err)
	}
	previousQuery, previousPermission := *dao.Q, service.PermissionSdk
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q = previousQuery; service.PermissionSdk = previousPermission })
	namespaces := map[string]bool{"app": true}
	resources := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var signed struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&signed); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		var body struct {
			Name        string              `json:"name"`
			VisibleType int32               `json:"visible_type"`
			UserID      int32               `json:"user_id"`
			Resource    permission.Resource `json:"resource"`
		}
		if err := json.Unmarshal([]byte(signed.Body), &body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/zpk/v2/openapi/namespace/get":
			if !namespaces[body.Name] {
				w.WriteHeader(404)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 1, "name": body.Name}})
			return
		case "/zpk/v2/openapi/namespace/create":
			if body.Name != "app_doc" || body.VisibleType != 1 {
				t.Errorf("unexpected namespace: %+v", body)
			}
			namespaces[body.Name] = true
		case "/zpk/v2/openapi/resource/check":
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"allowed": false}})
			return
		case "/zpk/v2/openapi/resource/set":
			if body.Resource.Type != "document_library" || body.UserID != 42 {
				t.Errorf("unexpected resource: %+v", body)
			}
			resources[body.Resource.Value] = true
		case "/zpk/v2/openapi/permission/add":
			if body.UserID != 42 || !resources[body.Resource.Value] {
				t.Errorf("unexpected owner grant: %+v", body)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": "success"})
	}))
	defer server.Close()
	service.PermissionSdk = permission.New(server.URL, app.New("test-app", "test-secret"))
	ctx, user := context.Background(), zpk.User{ID: 42, Username: "owner"}
	for _, namespace := range []string{"app_doc", "app"} {
		_, err := (Library{}).Create(ctx, user, entity.DocumentLibrary{Namespace: namespace, Identifie: "demo", Name: namespace}, nil)
		if err != nil {
			t.Fatalf("create %s without category: %v", namespace, err)
		}
		library, err := (Library{}).Get(ctx, namespace+"/demo")
		if err != nil || library.Name != namespace {
			t.Fatalf("read %s: %+v, %v", namespace, library, err)
		}
	}
	if !resources["app_doc/demo"] || !resources["app/demo"] {
		t.Fatalf("missing resources: %v", resources)
	}
	page, err := (Library{}).List(ctx, user, 1, 20)
	if err != nil || page.Total != 2 {
		t.Fatalf("owner list: %+v, %v", page, err)
	}
	page, err = (Library{}).List(ctx, zpk.User{ID: 99}, 1, 20)
	if err != nil || page.Total != 0 {
		t.Fatalf("other user list: %+v, %v", page, err)
	}
	page, err = (Library{}).List(ctx, zpk.User{ID: 99, Admin: true}, 1, 20)
	if err != nil || page.Total != 2 {
		t.Fatalf("admin list: %+v, %v", page, err)
	}
}
